package realcluster

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// 「外面的机器」分几份跑，步骤表在 machine_test.go。那几份文件带着标签，平常不编译，所以这里读源码核对：
// 这一份不带标签，每次跑测试都在

// outsideStep 表里的一行
type outsideStep struct {
	name, method, parts string
	needs               []string
}

// readSteps 表里的各行，与源码里写了的各步：只收一个 t、没有返回值、不以 t.Helper() 开头的方法
func readSteps(t *testing.T) (table []outsideStep, written []string) {
	t.Helper()
	files, err := filepath.Glob("machine_*test.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range parsed.Decls {
			f, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if f.Name.Name == "TestOutsideMachine" {
				table = append(table, stepRows(t, f)...)
			}
			if isStep(f) {
				written = append(written, f.Name.Name)
			}
		}
	}
	return table, written
}

func isStep(f *ast.FuncDecl) bool {
	if f.Recv == nil || f.Type.Results != nil || len(f.Type.Params.List) != 1 || len(f.Type.Params.List[0].Names) != 1 || f.Type.Params.List[0].Names[0].Name != "t" {
		return false
	}
	if receiver, ok := f.Recv.List[0].Type.(*ast.StarExpr); !ok || receiver.X.(*ast.Ident).Name != "outsideMachine" {
		return false
	}
	return !startsWithHelper(f.Body)
}

func startsWithHelper(body *ast.BlockStmt) bool {
	if len(body.List) == 0 {
		return false
	}
	first, ok := body.List[0].(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := first.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	called, ok := call.Fun.(*ast.SelectorExpr)
	return ok && called.Sel.Name == "Helper"
}

// stepRows 写成 {"名字", m.方法, "哪几份", "要靠的"} 的各行
func stepRows(t *testing.T, f *ast.FuncDecl) (rows []outsideStep) {
	t.Helper()
	text := func(e ast.Expr) string {
		lit, ok := e.(*ast.BasicLit)
		if !ok {
			t.Fatalf("步骤表里要直接写字，得到 %T", e)
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	ast.Inspect(f, func(n ast.Node) bool {
		row, ok := n.(*ast.CompositeLit)
		if !ok || row.Type != nil || len(row.Elts) != 4 {
			return true
		}
		method, ok := row.Elts[1].(*ast.SelectorExpr)
		if !ok {
			t.Fatalf("步骤表里第二样要写成 m.方法，得到 %T", row.Elts[1])
		}
		rows = append(rows, outsideStep{name: text(row.Elts[0]), method: method.Sel.Name, parts: text(row.Elts[2]), needs: strings.Fields(text(row.Elts[3]))})
		return false
	})
	return rows
}

// 每一步至少在一份里，要靠的前几步都在同一份的前面；写了的每一步都在表里
func TestOutsideMachineParts_NoStepLeftOut(t *testing.T) {
	table, written := readSteps(t)
	if len(table) < 20 || len(written) < 20 {
		t.Fatalf("只读到表里 %d 行、写了的 %d 步：读的办法不对了", len(table), len(written))
	}
	listed, inPart := map[string]bool{}, map[string][]string{}
	for _, s := range table {
		if listed[s.method] {
			t.Errorf("%s 在表里写了两行", s.method)
		}
		listed[s.method] = true
		if s.parts == "" || strings.Trim(s.parts, "123456789") != "" {
			t.Errorf("「%s」在哪几份里写的是 %q：要写第几份的数字，至少一份", s.name, s.parts)
		}
		for part := range strings.SplitSeq(s.parts, "") {
			for _, need := range s.needs {
				if !slices.Contains(inPart[part], need) {
					t.Errorf("第 %s 份里「%s」要靠 %s，它不在这一份的前面", part, s.name, need)
				}
			}
			inPart[part] = append(inPart[part], s.method)
		}
	}
	for _, method := range written {
		if !listed[method] {
			t.Errorf("写了 %s，表里没有它：哪一份都不会跑（不是一步的，开头写 t.Helper()）", method)
		}
	}
	// 流水线起的正好是这几份
	want := slices.Sorted(maps.Keys(inPart))
	workflow, err := os.ReadFile("../../.github/workflows/test.yml")
	if err != nil {
		t.Fatal(err)
	}
	lists := 0
	for _, list := range regexp.MustCompile(`'(\[[^']*"machine-[^']*\])'`).FindAllStringSubmatch(string(workflow), -1) {
		lists++
		var got []string
		for _, one := range regexp.MustCompile(`"machine-(\w+)"`).FindAllStringSubmatch(list[1], -1) {
			got = append(got, one[1])
		}
		if !slices.Equal(got, want) {
			t.Errorf("表里分成 %v，流水线里写的是 %s", want, list[1])
		}
	}
	if lists != 2 { // 全部都跑、几种 k3s 都跑的一处，只跑外面的机器的一处
		t.Errorf("test.yml 里有 %d 处列出各份，要两处", lists)
	}
}
