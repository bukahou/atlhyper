// Package frames 调用栈的一帧 → 线上那个提交里的仓库路径：在目录树上做路径后缀匹配（不要求应用的模块路径等于仓库地址，也不要求登记路径对照）。
//
// 按运行时分两种取法（Mapper）：Go / Python / Node 帧里有文件路径，取路径本身；JVM 帧里只有类全名与文件名，取「包路径 + 文件名」。
// 结果 exact（最长的后缀只有一处）/ ambiguous（几处一样长：先用登记的子目录缩小，还是几处就列出最多 MaxCandidates 个，⛔ 不挑一个）/ not_found。
package frames

import (
	"net/url"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master_v2/codeframe"
)

// 结果
const (
	MatchExact     = "exact"
	MatchAmbiguous = "ambiguous"
	MatchNotFound  = "not_found"
)

// MaxCandidates 几处一样长时最多列几个
const MaxCandidates = 5

// MaxProbes 目录树被截断时一帧最多给几个试读的路径
const MaxProbes = 5

// minSuffixSegments 后缀至少几段（「目录/文件名」），整条仓库路径都对上的（仓库根上的文件）除外
const minSuffixSegments = 2

// Frame 一帧（解析后的堆栈、日志或段上的源码位置）
type Frame struct {
	Function, File string
	Line           int
}

// Mapping 一帧对到仓库的结果
type Mapping struct {
	RepoPath   string   // exact 时
	Match      string   // MatchExact / MatchAmbiguous / MatchNotFound
	Candidates []string // ambiguous 时（最多 MaxCandidates 个，按路径排序）
	// Probes 目录树被截断、树里没找到时，逐个试读的路径（子目录在前、从长到短）
	Probes []string
}

// Index 一个提交下的目录树：按文件名分组
type Index struct {
	byBase    map[string][]string
	truncated bool
}

// NewIndex 由目录树的文件路径建；truncated = 托管没给全
func NewIndex(paths []string, truncated bool) *Index {
	idx := &Index{byBase: map[string][]string{}, truncated: truncated}
	for _, p := range paths {
		segs := strings.Split(p, "/")
		base := segs[len(segs)-1]
		idx.byBase[base] = append(idx.byBase[base], p)
	}
	return idx
}

// Truncated 目录树没给全
func (idx *Index) Truncated() bool { return idx.truncated }

// Has 树里有这个文件
func (idx *Index) Has(path string) bool {
	segs := strings.Split(path, "/")
	return slices.Contains(idx.byBase[segs[len(segs)-1]], path)
}

// Mapper 一种运行时拿什么去匹配
type Mapper interface {
	// Segments 去匹配的路径段（最后一段是文件名）；认不出时为 nil
	Segments(f Frame) []string
	// Probes 目录树被截断时逐个试读的仓库路径（不含子目录前缀，从长到短）
	Probes(segs []string) []string
}

// MapperFor 按帧的形状选：文件只有文件名（没有目录）且是 JVM 语言的源文件 → JVM；其余按路径
func MapperFor(f Frame) Mapper {
	if !strings.ContainsAny(f.File, "/\\") && jvmSource(f.File) && strings.Contains(f.Function, ".") {
		return jvmMapper{}
	}
	return pathMapper{}
}

// Map 一帧对到仓库路径；subdir 是登记的子目录（只用来缩小范围）
func Map(idx *Index, f Frame, subdir string) Mapping {
	if f.File == "" || codeframe.IsLibraryPath(f.File) {
		return Mapping{Match: MatchNotFound}
	}
	m := MapperFor(f)
	if strings.HasSuffix(f.File, ".go") && codeframe.ClassOf(f.Function, f.File) == codeframe.Lib {
		return Mapping{Match: MatchNotFound} // Go 标准库与运行时按函数名认（只对 Go 的帧；JVM 的类名名单会把自己的代码判成库，不用它）
	}
	segs := m.Segments(f)
	if len(segs) == 0 {
		return Mapping{Match: MatchNotFound}
	}
	best, bestLen := []string(nil), 0
	for _, p := range idx.byBase[segs[len(segs)-1]] {
		ps := strings.Split(p, "/")
		c := commonSuffix(segs, ps)
		if c < minSuffixSegments && c != len(ps) {
			continue
		}
		switch {
		case c > bestLen:
			best, bestLen = []string{p}, c
		case c == bestLen:
			best = append(best, p)
		}
	}
	if len(best) > 1 && subdir != "" {
		var under []string
		for _, p := range best {
			if strings.HasPrefix(p, strings.Trim(subdir, "/")+"/") {
				under = append(under, p)
			}
		}
		if len(under) > 0 {
			best = under
		}
	}
	switch {
	case len(best) == 1:
		return Mapping{RepoPath: best[0], Match: MatchExact}
	case len(best) > 1:
		slices.Sort(best)
		return Mapping{Match: MatchAmbiguous, Candidates: best[:min(len(best), MaxCandidates)]}
	}
	out := Mapping{Match: MatchNotFound}
	if idx.truncated {
		out.Probes = probesWithSubdir(m.Probes(segs), subdir)
	}
	return out
}

func probesWithSubdir(plain []string, subdir string) []string {
	var all []string
	if sd := strings.Trim(subdir, "/"); sd != "" {
		for _, p := range plain {
			all = append(all, sd+"/"+p)
		}
	}
	all = append(all, plain...)
	var out []string
	for _, p := range all {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
		if len(out) == MaxProbes {
			break
		}
	}
	return out
}

// commonSuffix 两组路径段从末尾起相同的段数
func commonSuffix(a, b []string) int {
	n := 0
	for i, j := len(a)-1, len(b)-1; i >= 0 && j >= 0 && a[i] == b[j]; i, j = i-1, j-1 {
		n++
	}
	return n
}

// pathMapper Go / Python / Node：帧里的文件路径（构建机上的绝对路径、-trimpath 的「模块路径/包内路径」、file:// 地址）
type pathMapper struct{}

func (pathMapper) Segments(f Frame) []string {
	p := strings.ReplaceAll(f.File, "\\", "/")
	if strings.Contains(p, "://") {
		u, err := url.Parse(p)
		if err != nil {
			return nil
		}
		p = u.Path
	}
	var segs []string
	for _, s := range strings.Split(p, "/") {
		if s != "" && s != "." {
			segs = append(segs, s)
		}
	}
	return segs
}

func (pathMapper) Probes(segs []string) []string {
	var out []string
	for i := 0; i+minSuffixSegments <= len(segs); i++ {
		out = append(out, strings.Join(segs[i:], "/"))
	}
	return out
}

// jvmMapper JVM：类全名去掉方法与内部类（$ 之后）→ 包路径 + 帧里的文件名
type jvmMapper struct{}

var jvmExts = []string{".java", ".kt", ".scala", ".groovy"}

func jvmSource(file string) bool {
	for _, e := range jvmExts {
		if strings.HasSuffix(file, e) {
			return true
		}
	}
	return false
}

func (jvmMapper) Segments(f Frame) []string {
	cls, _, ok := cutLast(f.Function, ".") // 去掉方法
	if !ok {
		return nil
	}
	cls, _, _ = strings.Cut(cls, "$") // 内部类
	pkg, _, ok := cutLast(cls, ".")   // 去掉类名
	if !ok {
		return []string{f.File}
	}
	return append(strings.Split(pkg, "."), f.File)
}

// jvmSourceRoots 常见的源码根（Maven / Gradle 的约定）
var jvmSourceRoots = []string{"src/main/java/", "src/main/kotlin/", ""}

func (jvmMapper) Probes(segs []string) []string {
	p := strings.Join(segs, "/")
	out := make([]string, 0, len(jvmSourceRoots))
	for _, root := range jvmSourceRoots {
		out = append(out, root+p)
	}
	return out
}

func cutLast(s, sep string) (before, after string, ok bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}
