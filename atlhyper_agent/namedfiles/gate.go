package namedfiles

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"AtlHyper/common/logger"
	"AtlHyper/model_v3/machine"
)

var log = logger.Module("NamedFiles")

const (
	// lookEvery 多久看一遍多了、换了、少了哪些：与接收器读得一样勤
	lookEvery = time.Second
	// maxHeld 最多同时开着几个
	maxHeld = 1000
	// closeAfter 不要了的隔多久才关：接收器可能正顺着链接去打开它，关了之后号码会给别的文件用
	closeAfter = 10 * time.Second
)

// errManyNames 有别的名字也指着这个文件（硬链接）：说不准是不是有人把别处的文件挂到了点名的目录里
var errManyNames = fmt.Errorf("这个文件不止一个名字：%w", fs.ErrPermission)

// Gate 点名的文件由它打开。接收器看的是它的目录：里面照原来的路径一层层放着，每个都指到已经打开、核对过的那一个
type Gate struct {
	dir     string
	allowed []Allowed

	mu     sync.Mutex
	wanted []string // 主控现在要的
	begun  begun    // 其中已经在读的
	fresh  []string // 其中刚点名、还没有开始读的；读不了的不算
	held   map[string]*held
	closed []retired
	states []machine.FileState
	said   map[string]bool // 说过一次的不再说
}

// held 打开着的一个
type held struct {
	file    *os.File
	info    fs.FileInfo
	real    string
	pattern string // 因为哪一条打开的
}

type retired struct {
	file *os.File
	at   time.Time
}

// NewGate dir 是给接收器看的目录，只有自己进得去；record 记着已经在读哪几条。上一次跑着时留下的先清掉：那些号码现在是别的文件
func NewGate(dir, record string, allowed []Allowed) (*Gate, error) {
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	return &Gate{dir: dir, allowed: allowed, begun: readBegun(record), held: map[string]*held{}, said: map[string]bool{}}, os.MkdirAll(dir, 0o700)
}

// Want 主控现在要的这几条；返回各条读不读得了，与其中还没有开始读的（见 Begin）。不要的当场就不给接收器了
func (g *Gate) Want(patterns []string) (states []machine.FileState, fresh []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !slices.Equal(g.wanted, patterns) {
		g.wanted = slices.Clone(patterns)
		g.begun.only(patterns)
		g.look()
	}
	return slices.Clone(g.states), slices.Clone(g.fresh)
}

// Keep 一直看着，直到 ctx 取消
func (g *Gate) Keep(ctx context.Context) {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			g.mu.Lock()
			g.look()
			g.mu.Unlock()
		}
	}
}

// look 看一遍：该开的开，换了的换，不要的拿掉
func (g *Gate) look() {
	keep := map[string]bool{}
	g.states, g.fresh = make([]machine.FileState, len(g.wanted)), nil
	for i, pattern := range g.wanted {
		state, readable, begun := machine.ReadNotAllowed, 0, g.begun.has(pattern)
		if at := slices.IndexFunc(g.allowed, func(a Allowed) bool { return a.Pattern == pattern }); at >= 0 {
			state, readable = g.open(g.allowed[at], keep, begun)
		}
		g.states[i] = machine.FileState{Path: pattern, State: state}
		if !begun && (state == machine.ReadOK || state == machine.ReadMissing || readable > 0) {
			g.fresh = append(g.fresh, pattern)
		}
	}
	for path, h := range g.held {
		if !keep[path] {
			g.unlink(path)
			g.retire(h)
		}
	}
	g.closed = slices.DeleteFunc(g.closed, func(r retired) bool {
		if time.Since(r.at) < closeAfter {
			return false
		}
		_ = r.file.Close()
		return true
	})
}

// open 准许的一条现在有哪些文件，开得了的都开着；还没有开始读的（begun 为假）只看，不给接收器
func (g *Gate) open(a Allowed, keep map[string]bool, begun bool) (state machine.ReadState, readable int) {
	found, denied := expand("/", strings.Split(strings.TrimPrefix(a.Pattern, "/"), "/"))
	elsewhere := false
	for _, path := range found {
		if keep[path] {
			readable++
			continue
		}
		h, err := openChecked(path)
		if err != nil {
			denied = denied || errors.Is(err, fs.ErrPermission)
			if errors.Is(err, errManyNames) {
				g.once("点名的文件另有名字（硬链接），不读", path, "")
			}
			continue
		}
		if !h.info.Mode().IsRegular() || !a.permits(h.real) {
			_ = h.file.Close()
			if h.info.Mode().IsRegular() {
				elsewhere = true
				g.once("点名的地方有一个指到别处的，不读", path, h.real)
			}
			continue
		}
		if !begun && !g.has(path) {
			_ = h.file.Close()
			readable++
			continue
		}
		if !g.has(path) && len(g.held) >= maxHeld {
			_ = h.file.Close()
			g.once("点名的文件太多，后面的不读", a.Pattern, "")
			continue
		}
		h.pattern = a.Pattern
		if err := g.hold(path, h); err != nil {
			g.once("点名的文件给不了接收器", path, err.Error())
			continue
		}
		keep[path] = true
		readable++
	}
	switch {
	case denied:
		return machine.ReadDenied, readable
	case readable > 0:
		return machine.ReadOK, readable
	case elsewhere && !strings.ContainsAny(a.Pattern, special): // 点名的那一个换了地方：再跑一次命令，跑的人看得到它指着哪里
		return machine.ReadNotAllowed, readable
	default:
		return machine.ReadMissing, readable
	}
}

func (g *Gate) has(path string) bool { return g.held[path] != nil }

func (g *Gate) once(what, path, real string) {
	if key := what + path + real; !g.said[key] && len(g.said) < maxHeld {
		g.said[key] = true
		log.Warn(what, "path", path, "real", real)
	}
}

// hold 与开着的是同一个时什么也不用做；换了的（日志轮转）把链接换成新的那一个
func (g *Gate) hold(path string, h *held) error {
	before := g.held[path]
	if before != nil && os.SameFile(before.info, h.info) {
		return h.file.Close()
	}
	link := filepath.Join(g.dir, path)
	err := os.MkdirAll(filepath.Dir(link), 0o700)
	if err == nil {
		next := filepath.Join(filepath.Dir(link), ".next") // 接收器不看点开头的。放在同一个目录里：5.19 以前的内核上，关好之后（sight）不许在两个目录之间改名
		_ = os.Remove(next)
		err = errors.Join(os.Symlink(byNumber(h.file), next), os.Rename(next, link))
	}
	if err != nil {
		_ = h.file.Close()
		return err
	}
	if before != nil {
		g.retire(before)
	}
	g.held[path] = h
	return nil
}

func (g *Gate) retire(h *held) { g.closed = append(g.closed, retired{h.file, time.Now()}) }

// unlink 拿掉一个，空了的目录一起拿掉
func (g *Gate) unlink(path string) {
	delete(g.held, path)
	for link := filepath.Join(g.dir, path); link != g.dir && os.Remove(link) == nil; link = filepath.Dir(link) {
	}
}

// expand 一层一层地找。filepath.Glob 碰到进不去的目录什么都不说，这里要说得出是没有还是不让看
func expand(dir string, rest []string) (found []string, denied bool) {
	name := rest[0]
	if !strings.ContainsAny(name, special) {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err != nil {
			return nil, errors.Is(err, fs.ErrPermission)
		}
		if len(rest) == 1 {
			return []string{path}, false
		}
		return expand(path, rest[1:])
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, errors.Is(err, fs.ErrPermission)
	}
	for _, entry := range entries {
		if ok, _ := filepath.Match(name, entry.Name()); !ok {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if len(rest) == 1 {
			found = append(found, path)
			continue
		}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			continue
		}
		more, no := expand(path, rest[1:])
		found, denied = append(found, more...), denied || no
	}
	return found, denied
}
