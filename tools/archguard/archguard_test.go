// Package archguard 只有测试，守着谁能用谁。只看不带测试的代码，测试里可以反着用。
//
//   - 主控的包分成几组，上面的组可以用下面的，反过来不行，同一层的几组互相不用：分组与上下次序在 groups_test.go
//   - 几个程序之间互不引用，共用的放在 common 与 model_v3：programs_test.go
package archguard

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	repoRoot     = "../.."
	modulePrefix = "AtlHyper/"
	masterDir    = "atlhyper_master"
	tablePath    = "tools/archguard/groups_test.go"
)

// 目录或模块名对不上时什么都查不到，也就什么都不报；低于这两个数就算没查成
const (
	minPackages = 150
	minImports  = 500
)

// packageUse 一个包用了另一个包。from、to 是 atlhyper_master 下面的文件夹
type packageUse struct{ from, to string }

// groupOf 包归哪一组，与管着它的是表里哪一行；没有哪一行管得到时两个都为空
func groupOf(pkg string, groups map[string]string) (group, row string) {
	for r, g := range groups {
		covers := pkg == r || strings.HasPrefix(pkg, strings.TrimSuffix(r, "/")+"/")
		if covers && len(r) > len(row) {
			group, row = g, r
		}
	}
	return group, row
}

// violations 哪些地方不合规则，每条写清怎么办。uses 的值是写着这条引用的文件
func violations(packages []string, uses map[packageUse][]string, groups map[string]string, order [][]string) []string {
	var out []string
	level := map[string]int{}
	for i, row := range order {
		for _, g := range row {
			level[g] = i
		}
	}
	usedRows := map[string]bool{}
	for _, pkg := range packages {
		group, row := groupOf(pkg, groups)
		if row == "" {
			out = append(out, fmt.Sprintf("%s/%s 没有分组：在 %s 的 packageGroups 里给它加一行，写明归哪一组（看它做什么，各组做什么见那张表里的注释）", masterDir, pkg, tablePath))
			continue
		}
		usedRows[row] = true
		if _, ok := level[group]; !ok {
			out = append(out, fmt.Sprintf("%s 里 %q 归的组 %q 不在 layers 里：改成已有的组，或在 layers 里给新组排一个位置", tablePath, row, group))
		}
	}
	for row := range groups {
		if !usedRows[row] {
			out = append(out, fmt.Sprintf("%s 里的 %q 没有管到任何包：包删了或挪走了，把这一行删掉或改成新位置", tablePath, row))
		}
	}
	for use, files := range uses {
		from, _ := groupOf(use.from, groups)
		to, _ := groupOf(use.to, groups)
		fromLevel, fromKnown := level[from]
		toLevel, toKnown := level[to]
		if from == to || !fromKnown || !toKnown || toLevel < fromLevel {
			continue
		}
		rule := fmt.Sprintf("下面的组用了上面的：%s 在 %s 下面", from, to)
		if toLevel == fromLevel {
			rule = fmt.Sprintf("同一层的组互相用了：%s 与 %s 在同一层", from, to)
		}
		out = append(out, fmt.Sprintf("%s（归 %s）用了 %s（归 %s），%s。引用写在 %s。"+
			"把要用的那几个类型、常量或函数挪到 %s 这一组或更下面的组；挪不动的，在 %s 这边写一个接口，由 %s 最外面那个包把实现传进来",
			use.from, from, use.to, to, rule, strings.Join(files, "、"), from, use.from, masterDir))
	}
	slices.Sort(out)
	return out
}

// sourceFile 一个源文件引用了本仓的哪些包。两样都从仓根写起，如 atlhyper_agent/agent.go、common/logger
type sourceFile struct {
	path string
	uses []string
}

// readSources 一个文件夹下面的源文件各引用了本仓的哪些包：只读引用段，不管编译条件，不算测试与 testdata
func readSources(t *testing.T, dir string) (files []sourceFile) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(repoRoot, dir), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name := entry.Name(); name == "testdata" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		file := sourceFile{path: filepath.ToSlash(rel)}
		for _, spec := range parsed.Imports {
			imported, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			if to, ok := strings.CutPrefix(imported, modulePrefix); ok {
				file.uses = append(file.uses, to)
			}
		}
		files = append(files, file)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// masterSource 主控有哪些包、互相怎么用。最外面那个包不算
func masterSource(t *testing.T) (packages []string, uses map[packageUse][]string) {
	t.Helper()
	uses = map[packageUse][]string{}
	for _, source := range readSources(t, masterDir) {
		file := strings.TrimPrefix(source.path, masterDir+"/")
		i := strings.LastIndex(file, "/")
		if i < 0 {
			continue
		}
		pkg := file[:i]
		if !slices.Contains(packages, pkg) {
			packages = append(packages, pkg)
		}
		for _, used := range source.uses {
			if to, ok := strings.CutPrefix(used, masterDir+"/"); ok {
				use := packageUse{from: pkg, to: to}
				uses[use] = append(uses[use], file)
			}
		}
	}
	return packages, uses
}

func TestMasterPackages_UseOnlyLowerGroups(t *testing.T) {
	if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err != nil {
		t.Fatalf("找不到仓库根：%v", err)
	}
	packages, uses := masterSource(t)
	if len(packages) < minPackages || len(uses) < minImports {
		t.Fatalf("只找到 %d 个包、%d 条引用，查的地方不对", len(packages), len(uses))
	}
	for _, v := range violations(packages, uses, packageGroups, layers) {
		t.Error(v)
	}
}

func TestGroupOf(t *testing.T) {
	table := map[string]string{
		"aiops": "shared", "aiops/": "detect", "aiops/enricher": "investigate",
		"ai": "investigate", "ai/untrusted": "shared", "service": "api", "service/sync": "intake",
	}
	for pkg, want := range map[string]string{
		"aiops":                  "shared",      // 只有它自己
		"aiops/incident":         "detect",      // 末尾带 / 的那一行
		"aiops/enricher":         "investigate", // 写得更长的算数
		"ai/llm/openai":          "investigate",
		"ai/untrusted/whatever":  "shared",
		"ailment":                "", // 只是开头几个字一样，不算在 ai 下面
		"service/query/chain":    "api",
		"service/sync":           "intake",
		"somewhere/without/rule": "",
	} {
		if got, _ := groupOf(pkg, table); got != want {
			t.Errorf("%s 归 %q，应为 %q", pkg, got, want)
		}
	}
}

func TestViolations(t *testing.T) {
	order := [][]string{{"low"}, {"left", "right"}, {"high"}}
	groups := map[string]string{"a": "low", "b": "left", "c": "right", "d": "high"}
	everyone := []string{"a", "b", "b/x", "c", "d"}
	tests := []struct {
		name     string
		packages []string
		from, to string
		groups   map[string]string // 空 = 用上面那张
		want     []string          // 报的那一条里要有的字；空 = 不该报
	}{
		{"上面的用下面的", everyone, "d", "a", nil, nil},
		{"隔着几层用下面的", everyone, "b/x", "a", nil, nil},
		{"同一组里互相用", everyone, "b", "b/x", nil, nil},
		{"下面的用上面的", everyone, "a", "d", nil, []string{"a（归 low）用了 d（归 high）", "low 在 high 下面", "a/file.go"}},
		{"同一层互相用", everyone, "b/x", "c", nil, []string{"b/x（归 left）用了 c（归 right）", "left 与 right 在同一层", "b/x/file.go"}},
		{"没有分组的包", append(slices.Clone(everyone), "new/one"), "new/one", "d", nil, []string{"atlhyper_master/new/one 没有分组", tablePath}},
		{"表里多出来的一行", []string{"a", "b", "c"}, "b", "a", nil, []string{`"d" 没有管到任何包`}},
		{"组名写错", []string{"a"}, "a", "a", map[string]string{"a": "lwo"}, []string{`"lwo" 不在 layers 里`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := groups
			if tt.groups != nil {
				table = tt.groups
			}
			uses := map[packageUse][]string{{from: tt.from, to: tt.to}: {tt.from + "/file.go"}}
			got := violations(tt.packages, uses, table, order)
			if len(tt.want) == 0 {
				if len(got) > 0 {
					t.Errorf("不该报：%v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("应只报一条，报了 %d 条：%v", len(got), got)
			}
			for _, part := range tt.want {
				if !strings.Contains(got[0], part) {
					t.Errorf("报的是 %q，里面没有 %q", got[0], part)
				}
			}
		})
	}
}
