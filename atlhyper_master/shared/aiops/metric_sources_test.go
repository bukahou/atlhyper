package aiops

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// metricSourceDirs 产出异常指标的代码在这几处
var metricSourceDirs = []string{".", "../severity", "../subject", "../../detect/aiops", "../../investigate/investigation", "../../investigate/nextstep"}

// producedMetricNames 扫 metricSourceDirs 下（含子包）的非测试代码：结构体字面量里 MetricName: 给的指标名
// （字符串字面量，或按名字找得到的字符串常量）；取自别的字段的（如 s.MetricName）是转抄，不是新产出的名字
func producedMetricNames(t *testing.T) (names map[string][]string, unresolved []string) {
	t.Helper()
	fset := token.NewFileSet()
	var files []*ast.File
	for _, dir := range metricSourceDirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			files = append(files, f)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	consts := map[string]string{}
	for _, f := range files {
		for _, decl := range f.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if i < len(vs.Values) {
						if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							consts[name.Name], _ = strconv.Unquote(lit.Value)
						}
					}
				}
			}
		}
	}
	names = map[string][]string{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			kv, ok := n.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			if key, ok := kv.Key.(*ast.Ident); !ok || key.Name != "MetricName" {
				return true
			}
			at := fset.Position(kv.Pos()).String()
			switch v := kv.Value.(type) {
			case *ast.BasicLit:
				s, _ := strconv.Unquote(v.Value)
				names[s] = append(names[s], at)
			case *ast.Ident:
				if s, ok := consts[v.Name]; ok {
					names[s] = append(names[s], at)
				} else {
					unresolved = append(unresolved, at+" "+v.Name)
				}
			case *ast.SelectorExpr:
				if s, ok := consts[v.Sel.Name]; ok {
					names[s] = append(names[s], at)
				} else if x, ok := v.X.(*ast.Ident); ok && (x.Name == "aiops" || x.Name == "baseline") {
					unresolved = append(unresolved, at+" "+x.Name+"."+v.Sel.Name)
				}
			}
			return true
		})
	}
	return names, unresolved
}

// 各提取器产出的指标名都在「指标 → 采集来源」表里：漏列的指标会被当成新证据（采集断了那一路的旧读数照样算），
// 新加指标时这里会报出来。阳性对照：扫得到字面量与常量两种写法
func TestMetricSources_CoverProducedMetrics(t *testing.T) {
	names, unresolved := producedMetricNames(t)
	for _, want := range []string{"psi_io", MetricRuntimeHeapBytes} {
		if len(names[want]) == 0 {
			t.Fatalf("扫描装置没扫到 %q（阳性对照）", want)
		}
	}
	if len(unresolved) > 0 {
		t.Errorf("找不到取值的指标名常量：%v", unresolved)
	}
	var missing []string
	for name, at := range names {
		if SourceOfMetric(name) == "" {
			missing = append(missing, name+"（"+at[0]+"）")
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("产出了、但「指标 → 采集来源」表里没有的指标：%v", missing)
	}
}

// 统计指标（写了叫法的）都有地方产出：没有人产出的不留在表里
func TestMetricSpecs_StatisticalAllProduced(t *testing.T) {
	names, _ := producedMetricNames(t)
	for name, spec := range metricSpecs {
		if spec.label != "" && len(names[name]) == 0 {
			t.Errorf("%s（%s）登记了，没有代码产出它", name, spec.label)
		}
	}
}
