// Package vendorguard 只有测试：模型厂商的知识只写在各家自己的包里（atlhyper_master/investigate/llm/<这家>），
// 交一份说明登记上（llm.Vendor），别处要按厂商分的事都从说明里读。别处认出是哪一家，加一家时就要多改一处，漏了也不报错。
//
//   - 各家的包以外：不许写厂商的名字（名字、显示名、链路里的名字、官方地址），按名字分支、按名字列的表都要先写它；
//     也不许直接引用某一家的包，引用它们的只有 atlhyper_master/investigate/llm/vendors
//   - 登记了的每一家，vendors 都要引用
//   - 按名字取说明、建客户端的包要引用 vendors：一家都没登记时认不出任何厂商，「没有密钥只能发到官方地址」也就拦不住
package vendorguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
	_ "AtlHyper/atlhyper_master/investigate/llm/vendors" // 登记各家模型厂商
)

const (
	repoRoot       = "../.."
	module         = "AtlHyper/"
	llmDir         = "atlhyper_master/investigate/llm"
	vendorsDir     = llmDir + "/vendors"
	minFiles       = 2000
	minAskPackages = 3
)

var watched = []string{"atlhyper_master", "atlhyper_station", "atlhyper_agent", "common", "model", "cmd"}

// exceptions 可以写厂商名字的文件，与为什么
var exceptions = map[string]string{
	"atlhyper_master/store/database/seeddata/seeddata.go": "新库的型号目录：库在下层，不能反过来用各家的说明；两边对得上由 investigate/llm/vendors 的测试核对",
	"model/apm/semconv_registry.go":                       "OpenTelemetry 约定里属性的开头，不是在认厂商",
}

// registryCalls 从登记的说明里取东西的：用到它们的包要引用 vendors
var registryCalls = []string{"Vendors", "VendorOf", "GenAIProviderName", "KeylessAddressAllowed", "NewLLMClient"}

// finding 一处：在哪一行、写的是什么
type finding struct {
	line int
	what string
}

// vendorNames 各家的名字、显示名、链路里的名字、官方地址
func vendorNames() (names []string) {
	for _, v := range llm.Vendors() {
		for _, name := range []string{v.ID, v.Name, v.GenAIName, v.OfficialURL} {
			if name != "" {
				names = append(names, name)
			}
		}
	}
	return names
}

// vendorPackages 各家的包：vendors 引用的那几个
func vendorPackages(t *testing.T) (packages []string) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(repoRoot, vendorsDir, "vendors.go"), nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range file.Imports {
		packages = append(packages, importedBy(spec))
	}
	if len(packages) != len(llm.Vendors()) {
		t.Fatalf("vendors 引用了 %d 个包，登记的有 %d 家：一家一个包，各登记一次", len(packages), len(llm.Vendors()))
	}
	return packages
}

func importedBy(spec *ast.ImportSpec) string {
	imported, _ := strconv.Unquote(spec.Path.Value)
	return imported
}

// knowsVendor 一个文件里认出是哪一家的地方
func knowsVendor(file *ast.File, set *token.FileSet, names, packages []string) (out []finding) {
	for _, spec := range file.Imports {
		if imported := importedBy(spec); slices.Contains(packages, imported) {
			out = append(out, finding{set.Position(spec.Pos()).Line, "引用 " + imported})
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		literal, ok := n.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return true
		}
		text, _ := strconv.Unquote(literal.Value)
		if slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(strings.TrimSpace(text), name) }) {
			out = append(out, finding{set.Position(literal.Pos()).Line, strconv.Quote(text)})
		}
		return true
	})
	return out
}

// callsRegistry 一个文件用到 llm 包里 calls 这几个函数的那一行（没有是 0）
func callsRegistry(file *ast.File, set *token.FileSet, calls ...string) (line int) {
	registry := ""
	for _, spec := range file.Imports {
		if importedBy(spec) == module+llmDir {
			registry = path.Base(llmDir)
			if spec.Name != nil {
				registry = spec.Name.Name
			}
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok && registry != "" && slices.Contains(calls, s.Sel.Name) {
			if from, ok := s.X.(*ast.Ident); ok && from.Name == registry {
				line = set.Position(s.Pos()).Line
			}
		}
		return true
	})
	return line
}

func importsVendors(file *ast.File) bool {
	return slices.ContainsFunc(file.Imports, func(spec *ast.ImportSpec) bool { return importedBy(spec) == module+vendorsDir })
}

// eachProgramFile 逐个看程序文件（不算测试），path 从仓库的最外层写起
func eachProgramFile(t *testing.T, visit func(path string, file *ast.File, set *token.FileSet)) {
	t.Helper()
	for _, dir := range watched {
		err := filepath.WalkDir(filepath.Join(repoRoot, dir), func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return err
			}
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, name, nil, 0)
			if err != nil {
				return err
			}
			relative, err := filepath.Rel(repoRoot, name)
			if err != nil {
				return err
			}
			visit(filepath.ToSlash(relative), file, set)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestVendorKnowledge_OnlyInVendorPackages(t *testing.T) {
	names, packages := vendorNames(), vendorPackages(t)
	files, needed := 0, map[string]bool{}
	asks, registers := map[string]string{}, map[string]bool{} // 包 → 哪里在取；包 → 引用了 vendors
	eachProgramFile(t, func(name string, file *ast.File, set *token.FileSet) {
		files++
		in := path.Dir(name)
		if slices.Contains(packages, module+in) || in == vendorsDir {
			return
		}
		if line := callsRegistry(file, set, "Register"); line > 0 {
			t.Errorf("%s:%d 登记了一家模型厂商，%s 却没引用这个包：主控里没有它", name, line, vendorsDir)
		}
		found := knowsVendor(file, set, names, packages)
		if exceptions[name] != "" {
			needed[name] = len(found) > 0
			return
		}
		for _, f := range found {
			t.Errorf("%s:%d 认出是哪一家模型厂商：%s。写进那一家的说明（llm.Vendor），这里从说明里读", name, f.line, f.what)
		}
		if line := callsRegistry(file, set, registryCalls...); line > 0 {
			asks[in] = name + ":" + strconv.Itoa(line)
		}
		registers[in] = registers[in] || importsVendors(file)
	})
	for in, where := range asks {
		if !registers[in] {
			t.Errorf("%s 从登记的说明里取东西，%s 却没引用 %s：一家都没登记时什么都认不出", where, in, vendorsDir)
		}
	}
	if files < minFiles || len(asks) < minAskPackages {
		t.Fatalf("只看了 %d 个文件、其中 %d 个包用到登记的说明，查的地方或认法不对", files, len(asks))
	}
	for name := range exceptions {
		if !needed[name] {
			t.Errorf("%s 里已经不写厂商的名字了：把 exceptions 里的这一行删掉", name)
		}
	}
}

// 认得出来的与不该认的各种写法
func TestKnowsVendor(t *testing.T) {
	const vendorPackage = module + llmDir + "/bedrock"
	tests := []struct {
		name    string
		imports string
		body    string
		want    string // 报的那一处里要有的字；空 = 不该报
	}{
		{"按名字分支", ``, `_ = provider == "bedrock"`, `"bedrock"`},
		{"不等于", ``, `_ = provider != "anthropic"`, `"anthropic"`},
		{"switch", ``, `switch provider { case "gemini": }`, `"gemini"`},
		{"按名字列的表", ``, `_ = map[string]bool{"ollama": true}`, `"ollama"`},
		{"先起名再比", ``, `const local = "ollama"; _ = provider == local`, `"ollama"`},
		{"不分大小写地比", ``, `_ = strings.EqualFold(provider, "OpenAI")`, `"OpenAI"`},
		{"认开头", ``, `_ = strings.HasPrefix(provider, "openai")`, `"openai"`},
		{"链路里的名字", ``, `_ = name == "aws.bedrock"`, `"aws.bedrock"`},
		{"显示名", ``, `_ = name == "Anthropic Claude"`, `"Anthropic Claude"`},
		{"官方地址", ``, `_ = "https://api.anthropic.com"`, `"https://api.anthropic.com"`},
		{"引用一家的包", `_ "` + vendorPackage + `"`, ``, "引用 " + vendorPackage},
		{"引用登记各家的包", `_ "` + module + vendorsDir + `"`, ``, ""},
		{"从说明里读", `"` + module + llmDir + `"`, `v, _ := llm.VendorOf(provider); _ = v.NeedsRegion`, ""},
		{"句子里提到", ``, `_ = "Claude、OpenAI 等"`, ""},
		{"别的名字", ``, `_ = provider == "slack"`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, "x.go", "package x\n\nimport (\n\t"+tt.imports+"\n)\n\nfunc f(provider, name string) {\n\t"+tt.body+"\n}\n", 0)
			if err != nil {
				t.Fatal(err)
			}
			got := knowsVendor(file, set, vendorNames(), []string{vendorPackage})
			if tt.want == "" {
				if len(got) > 0 {
					t.Errorf("不该报：%v", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0].what, tt.want) {
				t.Errorf("应报一处、里面有 %q，报的是 %v", tt.want, got)
			}
		})
	}
}
