// Package goldenfile 测试用：把现在的结果与 testdata 里存着的对照文件逐行比。
//
// 对照文件是一行一项的文本，随代码一起提交：代码有意变了就重写它，变了什么在 git diff 里逐行看得见。
package goldenfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	// shownLines 不一样时最多列出几行，其余只说还有多少
	shownLines = 24
	// lookAhead 两边对不上时往后找多少行看能不能重新对上
	lookAhead = 400
)

// Check got 与对照文件 path（相对测试所在的包）逐行相同；update 为真时改用 got 重写它。
// rewrite 是重写用的命令，在那个包的目录里跑：不一样时写在报错里
func Check(t testing.TB, path, got string, update bool, rewrite string) {
	t.Helper()
	if !strings.HasSuffix(got, "\n") {
		got += "\n"
	}
	if update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读不到对照文件：%v\n还没有的话，在这个包的目录里跑：%s", err, rewrite)
	}
	if got == string(want) {
		return
	}
	t.Errorf("现在的代码与对照文件 %s 不一样（- 对照文件里的，+ 现在的）：\n%s\n"+
		"不是有意改的，就是改坏了。有意改的，在这个包的目录里跑 %s，再用 git diff 逐行看是不是只变了要变的", path, Diff(string(want), got), rewrite)
}

// Diff 两份文本哪几行不一样，每处写明在第几行；太多时只列前面的
func Diff(want, got string) string {
	w, g := strings.Split(strings.TrimSuffix(want, "\n"), "\n"), strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	var out []string
	removed, added := 0, 0
	note := func(mark string, line int, text string) {
		if len(out) < shownLines {
			out = append(out, fmt.Sprintf("%s 第 %d 行 %.300s", mark, line, text))
		}
	}
	for i, j := 0, 0; i < len(w) || j < len(g); {
		if i < len(w) && j < len(g) && w[i] == g[j] {
			i, j = i+1, j+1
			continue
		}
		di, dj := nextMatch(w[i:], g[j:])
		for k := range di {
			note("-", i+k+1, w[i+k])
		}
		for k := range dj {
			note("+", j+k+1, g[j+k])
		}
		i, j, removed, added = i+di, j+dj, removed+di, added+dj
	}
	if rest := removed + added - len(out); rest > 0 {
		out = append(out, fmt.Sprintf("……还有 %d 行没有列出来", rest))
	}
	return strings.Join(append(out, fmt.Sprintf("一共少了 %d 行、多了 %d 行", removed, added)), "\n")
}

// nextMatch 两边各跳过几行之后又对得上（跳过的合计最少）；往后 lookAhead 行里都对不上时把剩下的全算不一样
func nextMatch(w, g []string) (skipWant, skipGot int) {
	for total := 1; total <= lookAhead; total++ {
		for a := max(0, total-len(g)); a <= min(total, len(w)); a++ {
			b := total - a
			if a == len(w) && b == len(g) || a < len(w) && b < len(g) && w[a] == g[b] {
				return a, b
			}
		}
	}
	return len(w), len(g)
}
