// Package folderlimit 只有测试，守着 Go 代码的文件夹：
//
//   - 一个文件夹里平铺的 Go 文件不超过 30 个，不算测试。超过的记在 crowded 里，每行写明为什么不拆
//   - 从各程序的文件夹往下不超过 4 层（atlhyper_master_v2/a/b/c/d 是 4 层）。超过的记在 deep 里，每行写明理由
//
// 放测试数据的 testdata 两条都不算。页面的同两条规则在 atlhyper_web/scripts/folder-limit.test.ts。
package folderlimit

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	repoRoot  = "../.."
	tableFile = "tools/folderlimit/exceptions_test.go"
	// minFolders 目录走错时什么都查不到，也就什么都不报；有 Go 文件的文件夹低于这个数就算没查成
	minFolders = 200
)

// limit 一条规则：量出来的数最多是多少、记在哪张名单里、报错时怎么说
type limit struct {
	max   int
	table string
	now   string // 现在是多少，带一个 %d
	fix   string // 超过了怎么办
}

var (
	flatLimit = limit{
		max:   30,
		table: "crowded",
		now:   "平铺了 %d 个 Go 文件（不算测试）",
		fix:   "把做同一件事的几个挪进子文件夹；每个文件一种东西、分开反而难找的，在 " + tableFile + " 的 crowded 里加一行，写明为什么不拆",
	}
	depthLimit = limit{
		max:   4,
		table: "deep",
		now:   "在第 %d 层",
		fix:   "挪到上面一层，或去掉中间只装着一个文件夹的那一层；离不开的，在 " + tableFile + " 的 deep 里加一行，写明理由",
	}
)

// violations 哪些文件夹不合规则，每条写清怎么办。measured 是现在量到的数，reasons 是名单：文件夹 → 理由
func (l limit) violations(measured map[string]int, reasons map[string]string) []string {
	var out []string
	for folder, n := range measured {
		if _, listed := reasons[folder]; !listed && n > l.max {
			out = append(out, fmt.Sprintf("%s "+l.now+"，超过 %d：%s", folder, n, l.max, l.fix))
		}
	}
	for folder, reason := range reasons {
		n, exists := measured[folder]
		switch {
		case !exists:
			out = append(out, fmt.Sprintf("%s 已经没有了：从 %s 的 %s 里删掉这一行；是搬走了的，改成新位置", folder, tableFile, l.table))
		case n <= l.max:
			out = append(out, fmt.Sprintf("%s 现在"+l.now+"，已经不超过 %d：从 %s 的 %s 里删掉这一行", folder, n, l.max, tableFile, l.table))
		case strings.TrimSpace(reason) == "":
			out = append(out, fmt.Sprintf("%s 在 %s 的 %s 里没写理由：写明为什么不拆", folder, tableFile, l.table))
		}
	}
	slices.Sort(out)
	return out
}

// measureFolders 每个有 Go 文件的文件夹（从仓根写起）平铺了几个不是测试的、在第几层。页面那边另有一份，这里不看
func measureFolders(t *testing.T) (files, depth map[string]int) {
	t.Helper()
	files, depth = map[string]int{}, map[string]int{}
	err := filepath.WalkDir(repoRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name := entry.Name(); name == "atlhyper_web" || name == "testdata" || (strings.HasPrefix(name, ".") && path != repoRoot) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, filepath.Dir(path))
		if err != nil {
			return err
		}
		folder := filepath.ToSlash(rel)
		depth[folder] = strings.Count(folder, "/")
		if !strings.HasSuffix(path, "_test.go") {
			files[folder]++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(depth) < minFolders {
		t.Fatalf("只找到 %d 个有 Go 文件的文件夹，查的地方不对", len(depth))
	}
	return files, depth
}

func TestGoFolders_FlatAndShallow(t *testing.T) {
	if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err != nil {
		t.Fatalf("找不到仓库根：%v", err)
	}
	files, depth := measureFolders(t)
	for _, v := range append(flatLimit.violations(files, crowded), depthLimit.violations(depth, deep)...) {
		t.Error(v)
	}
}

func TestViolations(t *testing.T) {
	tests := []struct {
		name     string
		rule     limit
		measured map[string]int
		reasons  map[string]string
		want     string // 空 = 不该报
	}{
		{"名单外正好 30 个", flatLimit, map[string]int{"a": 30}, nil, ""},
		{"名单外 31 个", flatLimit, map[string]int{"a": 31}, nil, "a 平铺了 31 个 Go 文件（不算测试），超过 30：把做同一件事的几个挪进子文件夹"},
		{"名单里写了理由", flatLimit, map[string]int{"a": 90}, map[string]string{"a": "一张表一个文件"}, ""},
		{"名单里理由空着", flatLimit, map[string]int{"a": 90}, map[string]string{"a": " "}, "a 在 " + tableFile + " 的 crowded 里没写理由"},
		{"名单里已经不超过", flatLimit, map[string]int{"a": 30}, map[string]string{"a": "待拆"}, "a 现在平铺了 30 个 Go 文件（不算测试），已经不超过 30"},
		{"名单里的没有了", flatLimit, map[string]int{"b": 3}, map[string]string{"a": "待拆"}, "a 已经没有了"},
		{"正好 4 层", depthLimit, map[string]int{"p/a/b/c/d": 4}, nil, ""},
		{"5 层", depthLimit, map[string]int{"p/a/b/c/d/e": 5}, nil, "p/a/b/c/d/e 在第 5 层，超过 4：挪到上面一层"},
		{"名单里的已经挪浅了", depthLimit, map[string]int{"p/a": 1}, map[string]string{"p/a": "理由"}, "p/a 现在在第 1 层，已经不超过 4"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.rule.violations(tt.measured, tt.reasons)
			if tt.want == "" && len(got) > 0 {
				t.Errorf("不该报：%v", got)
			}
			if tt.want != "" && (len(got) != 1 || !strings.HasPrefix(got[0], tt.want)) {
				t.Errorf("报的是 %v，应以 %q 开头", got, tt.want)
			}
		})
	}
}
