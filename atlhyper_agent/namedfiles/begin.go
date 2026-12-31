package namedfiles

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// Existing 开始读一个文件的时候它已经有的内容：开头的一段，与一共多少字节
type Existing struct {
	Path string
	Head []byte
	Size int64
	// Again 主控去掉过、又点名的，去掉的那一阵里没有别的条目在读：接收器要是还认得它，记着的是去掉那时读到的地方
	Again bool
}

// Begin 开始读刚点名的那几条：它们现在就有的内容交给 skip，让接收器当成读过了；之后才给接收器看。
// 接收器要停着。headSize 是它看开头多少字节认一个文件
func (g *Gate) Begin(headSize int, skip func([]Existing) error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.fresh) == 0 {
		return
	}
	fresh := g.fresh
	before := maps.Clone(g.held) // 早就开着的（原来属于另一条）接收器认得
	again := g.begun.start(fresh)
	g.look()
	var existing []Existing
	for path, h := range g.held {
		if before[path] != nil || !slices.Contains(fresh, h.pattern) { // 就在这一刻轮转出来的，属于早就在读的那几条
			continue
		}
		one, err := h.existing(headSize)
		if err != nil {
			log.Warn("看不了点名的文件原来有多长，原有的内容会一起送出去", "path", path, "err", err)
			continue
		}
		if one.Size > 0 {
			one.Path, one.Again = path, matchesAny(again, path) && !h.among(before)
			existing = append(existing, one)
		}
	}
	if err := skip(existing); err != nil {
		log.Warn("没有跳过点名的文件里原有的内容，会一起送出去", "files", len(existing), "err", err)
	}
	g.begun.write()
}

func matchesAny(patterns []string, path string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool {
		ok, err := filepath.Match(p, path)
		return ok && err == nil
	})
}

// among 与其中一个是同一个文件，只是名字不同（软链接）
func (h *held) among(others map[string]*held) bool {
	for _, other := range others {
		if os.SameFile(other.info, h.info) {
			return true
		}
	}
	return false
}

// existing 只读开头的一段。从头指好位置读：Mac 上几次打开的是同一个，读到哪了是共用的
func (h *held) existing(headSize int) (Existing, error) {
	file, err := os.Open(byNumber(h.file))
	if err != nil {
		return Existing{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return Existing{}, err
	}
	head := make([]byte, min(int64(headSize), info.Size()))
	if n, err := file.ReadAt(head, 0); err != nil && !(errors.Is(err, io.EOF) && n > 0) {
		return Existing{}, err
	} else {
		head = head[:n]
	}
	return Existing{Head: head, Size: info.Size()}, nil
}

// maxDropped 去掉过的最多记几条。更早去掉的，接收器早就忘了
const maxDropped = 100

// begun 已经在读哪几条，记在盘上：停了再起来时，停着时写的、新来的照补，不当成刚点名的。
// 读过、主控去掉了的也记着：接收器过几轮才忘掉它们读到哪了，忘之前又点名的，不能从去掉那一刻接着读
type begun struct {
	file    string
	Reading []string `json:"reading"`
	Dropped []string `json:"dropped"`
}

// readBegun 没有这个文件的是刚装的，或早先的程序装的：都当成刚点名的，接收器认得的那几个照样接着读
func readBegun(file string) begun {
	b := begun{file: file}
	content, err := os.ReadFile(file)
	if err == nil && json.Unmarshal(content, &b.Reading) != nil { // 只有在读的那几条的是早先的格式
		err = json.Unmarshal(content, &b)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Warn("已经在读哪几个文件的记录读不了，都当成刚点名的", "err", err)
	}
	return b
}

func (b *begun) has(pattern string) bool { return slices.Contains(b.Reading, pattern) }

// start 开始读这几条；返回其中去掉过的
func (b *begun) start(fresh []string) (again []string) {
	b.Reading = append(b.Reading, fresh...)
	b.Dropped = slices.DeleteFunc(b.Dropped, func(p string) bool {
		back := slices.Contains(fresh, p)
		if back {
			again = append(again, p)
		}
		return back
	})
	return again
}

// only 主控不要了的挪到去掉过的里面：以后又要的时候从那一刻起
func (b *begun) only(wanted []string) {
	before := len(b.Reading)
	b.Reading = slices.DeleteFunc(b.Reading, func(p string) bool {
		gone := !slices.Contains(wanted, p)
		if gone {
			b.Dropped = append(b.Dropped, p)
		}
		return gone
	})
	b.Dropped = b.Dropped[max(0, len(b.Dropped)-maxDropped):]
	if len(b.Reading) != before {
		b.write()
	}
}

func (b *begun) write() {
	content, err := json.Marshal(b)
	if err == nil {
		if err = os.WriteFile(b.file+".new", content, 0o600); err == nil {
			err = os.Rename(b.file+".new", b.file)
		}
	}
	if err != nil {
		log.Warn("没有记下已经在读哪几个文件", "file", b.file, "err", err)
	}
}
