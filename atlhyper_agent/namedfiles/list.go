package namedfiles

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// Allowed 准许读的一条
type Allowed struct {
	Pattern string // 点名时写的，可以带 *；与主控说的逐字比
	Real    string // 其中固定的那几层目录解析成真的，后面的照旧
	// Links 点名的那个文件本来就是软链接（current.log 指着当天的）时，它指到的目录。带 * 的没有：里面的软链接是谁放的说不准
	Links []string
}

const special = `*?[\`

// Draw 照要读的几条现在的样子写下名单。由 root 跑
func Draw(patterns []string) []Allowed {
	var out []Allowed
	for _, pattern := range patterns {
		dir, rest := fixedDir(pattern)
		real := realDir(dir)
		a := Allowed{Pattern: pattern, Real: filepath.Join(quoted(real), rest)}
		if !strings.ContainsAny(pattern, special) {
			a.look(real)
		}
		out = append(out, a)
	}
	return out
}

// look 点名的只有这一个文件时，看它现在是什么；real 是它所在的目录
func (a *Allowed) look(real string) {
	target, err := filepath.EvalSymlinks(a.Pattern)
	switch {
	case err != nil: // 还没有
	case isLink(a.Pattern):
		into := realDir(filepath.Dir(target))
		if within(real, into) { // 指着旁边或下面的：明天指的是另一个，也在这里面
			into = real
		}
		a.Links = []string{into}
	default: // 大小写写得与盘上的不一样时（Mac），照盘上的。⛔ 只认还在这个目录里的：有几个名字的文件，说的可能是别处的那一个
		if name, err := realName(target); err == nil && filepath.Dir(name) == real {
			a.Real = quoted(name)
		}
	}
}

func isLink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

// fixedDir 前面没有通配符的几层目录，与剩下的
func fixedDir(pattern string) (dir, rest string) {
	at := strings.IndexAny(pattern, special)
	if at < 0 {
		at = len(pattern)
	}
	at = strings.LastIndexByte(pattern[:at], '/')
	return pattern[:max(at, 1)], strings.TrimPrefix(pattern[at:], "/")
}

func quoted(dir string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(dir)
}

// within file 在 dir 里面，或就是它
func within(dir, file string) bool {
	return dir == file || strings.HasPrefix(file, strings.TrimSuffix(dir, "/")+"/")
}

// permits 真的是 real 的这个文件，照这一条能不能读
func (a Allowed) permits(real string) bool {
	if ok, err := filepath.Match(a.Real, real); err == nil && ok {
		return true
	}
	return slices.ContainsFunc(a.Links, func(dir string) bool { return within(dir, real) })
}

// 名单写成几行：file= 开始一条，后面跟着它的 real=、link=
const (
	keyFile = "file="
	keyReal = "real="
	keyLink = "link="
)

// EncodeList 写成几行。目录名里带换行的写不下，不写：以后那一条读不到，也不会多出一条来
func EncodeList(list []Allowed) string {
	var b strings.Builder
	for _, a := range list {
		if strings.ContainsFunc(a.Pattern+a.Real, unicode.IsControl) {
			continue
		}
		b.WriteString(keyFile + a.Pattern + "\n" + keyReal + a.Real + "\n")
		for _, dir := range a.Links {
			if !strings.ContainsFunc(dir, unicode.IsControl) {
				b.WriteString(keyLink + dir + "\n")
			}
		}
	}
	return b.String()
}

var errList = errors.New("准许读哪些文件的名单读不懂")

// ParseList 读回来；有一行不对就整份不认
func ParseList(text string) ([]Allowed, error) {
	var out []Allowed
	for line := range strings.Lines(text) {
		line = strings.TrimSuffix(line, "\n")
		if pattern, ok := strings.CutPrefix(line, keyFile); ok {
			out = append(out, Allowed{Pattern: pattern})
			continue
		}
		real, isReal := strings.CutPrefix(line, keyReal)
		link, isLink := strings.CutPrefix(line, keyLink)
		if len(out) == 0 || !isReal && !isLink || !filepath.IsAbs(real) && !filepath.IsAbs(link) {
			return nil, errList
		}
		if last := &out[len(out)-1]; isReal {
			last.Real = real
		} else {
			last.Links = append(last.Links, link)
		}
	}
	return out, nil
}

// ReadList 没有这个文件的（早先装的）是空的名单：一个文件都不准
func ReadList(file string) ([]Allowed, error) {
	content, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseList(string(content))
}

// Dir 这一条的文件都在哪个目录里面（真的在哪，最深的、不带通配符的那一层）；pattern = 后面带着通配符，要看目录里有哪些才知道是谁
func (a Allowed) Dir() (dir string, pattern bool) {
	dir, rest := fixedDir(a.Real)
	return dir, strings.ContainsAny(rest, special)
}
