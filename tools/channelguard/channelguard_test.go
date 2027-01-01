// Package channelguard 只有测试：一种通知渠道的知识只写在它自己的包里（atlhyper_master/notify/channel/<这一种>），
// 交一份说明登记上（channel.Description），别处要按渠道分的事都从说明里读。别处认出是哪一种，加一种时就要多改一处，漏了也不报错。
//
//   - 各种渠道的包以外：不许写渠道的名字（按名字分支、按名字列的表都要先写它），不许用接口里属于某一种的那一段，
//     也不许直接引用某一种的包，引用它们的只有 atlhyper_master/notify/channel/channels
//   - 登记了的每一种，channels 都要引用
//   - 从登记的说明里取东西的包要引用 channels：一种都没登记时什么都认不出
package channelguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/notify/channel"
	_ "AtlHyper/atlhyper_master/notify/channel/channels" // 登记各种通知渠道
	"AtlHyper/atlhyper_master/shared/model"
)

const (
	repoRoot       = "../.."
	module         = "AtlHyper/"
	channelDir     = "atlhyper_master/notify/channel"
	channelsDir    = channelDir + "/channels"
	minFiles       = 2000
	minAskPackages = 6
)

var watched = []string{"atlhyper_master", "atlhyper_station", "atlhyper_agent", "common", "model", "cmd"}

// exceptions 可以认出是哪一种的文件，与为什么
var exceptions = map[string]string{
	"atlhyper_master/auth/accountmail/mailer.go":               "给成员寄验证码与通知：只有邮件这一种寄法，不是在挑渠道",
	"atlhyper_master/auth/localaccounts/mail_code.go":          "email 是表单里成员的邮箱那一格",
	"atlhyper_master/api/operations/user_roster.go":            "email 是表单里成员的邮箱那一格",
	"atlhyper_master/api/gateway/handler/account/failure.go":   "email 是表单里成员的邮箱那一格",
	"atlhyper_master/api/gateway/handler/admin/user_roster.go": "email 是审计里成员原来的邮箱那一项",
	"atlhyper_master/api/query/querytest/shops.go":             "测试用的服务清单里有一个服务叫 email",
}

// registryCalls 从登记的说明里取东西的：用到它们的包要引用 channels
var registryCalls = []string{"Descriptions", "DescriptionOf", "ValidateReceiver", "MergeConfig", "ShowConfig", "NewReceiverNotifier", "NewReceiverSender", "ReceiverSecrets"}

// knowledge 各种渠道的名字、包，与接口里属于它们的那几段（字段名、里面的字段名、结构名）
type knowledge struct {
	names, packages               []string
	sections, inSections, structs []string
}

// finding 一处：在哪一行、写的是什么
type finding struct {
	line int
	what string
}

func known(t *testing.T) (k knowledge) {
	t.Helper()
	for _, d := range channel.Descriptions() {
		k.names = append(k.names, d.Type)
	}
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(repoRoot, channelsDir, "channels.go"), nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range file.Imports {
		k.packages = append(k.packages, importedBy(spec))
	}
	request, shown := reflect.TypeFor[model.NotifyReceiverRequest](), reflect.TypeFor[model.NotifyReceiver]()
	for field := range request.Fields() {
		if field.Type.Kind() != reflect.Pointer || field.Type.Elem().Kind() != reflect.Struct {
			continue
		}
		k.sections = append(k.sections, field.Name)
		in := []reflect.Type{field.Type.Elem()}
		if same, ok := shown.FieldByName(field.Name); ok {
			in = append(in, same.Type.Elem())
		}
		for _, section := range in {
			k.structs = append(k.structs, section.Name())
			for inner := range section.Fields() {
				k.inSections = append(k.inSections, inner.Name)
			}
		}
	}
	if n := len(k.names); n < 2 || len(k.packages) != n || len(k.sections) != n {
		t.Fatalf("登记的有 %d 种，channels 引用了 %d 个包，接口里有 %d 段：一种一个包、一段", n, len(k.packages), len(k.sections))
	}
	return k
}

func importedBy(spec *ast.ImportSpec) string {
	imported, _ := strconv.Unquote(spec.Path.Value)
	return imported
}

// knowsChannel 一个文件里认出是哪一种的地方
func (k knowledge) knowsChannel(file *ast.File, set *token.FileSet) (out []finding) {
	report := func(n ast.Node, what string) { out = append(out, finding{set.Position(n.Pos()).Line, what}) }
	for _, spec := range file.Imports {
		if imported := importedBy(spec); slices.Contains(k.packages, imported) {
			report(spec, "引用 "+imported)
		}
	}
	section := func(e ast.Expr) (string, bool) { // x.Slack、x.Email
		s, ok := e.(*ast.SelectorExpr)
		if !ok || !slices.Contains(k.sections, s.Sel.Name) {
			return "", false
		}
		return s.Sel.Name, true
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BasicLit:
			text, _ := strconv.Unquote(n.Value)
			if n.Kind == token.STRING && slices.ContainsFunc(k.names, func(name string) bool { return strings.EqualFold(strings.TrimSpace(text), name) }) {
				report(n, strconv.Quote(text))
			}
		case *ast.SelectorExpr:
			if slices.Contains(k.structs, n.Sel.Name) {
				report(n, n.Sel.Name)
			}
			if name, ok := section(n.X); ok && slices.Contains(k.inSections, n.Sel.Name) {
				report(n, name+"."+n.Sel.Name)
			}
		case *ast.BinaryExpr:
			if name, ok := section(n.X); ok {
				if with, isIdent := n.Y.(*ast.Ident); isIdent && with.Name == "nil" {
					report(n, name+" "+n.Op.String()+" nil")
				}
			}
		}
		return true
	})
	return out
}

// callsRegistry 一个文件用到 channel 包里 calls 这几个函数的那一行（没有是 0）
func callsRegistry(file *ast.File, set *token.FileSet, calls ...string) (line int) {
	registry := ""
	for _, spec := range file.Imports {
		if importedBy(spec) == module+channelDir {
			registry = path.Base(channelDir)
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

// eachProgramFile 逐个看程序文件（不算测试），name 从仓库的最外层写起
func eachProgramFile(t *testing.T, visit func(name string, file *ast.File, set *token.FileSet)) {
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

func TestChannelKnowledge_OnlyInChannelPackages(t *testing.T) {
	k := known(t)
	files, needed := 0, map[string]bool{}
	asks, registers := map[string]string{}, map[string]bool{} // 包 → 哪里在取；包 → 引用了 channels（或某一种的包）
	eachProgramFile(t, func(name string, file *ast.File, set *token.FileSet) {
		files++
		in := path.Dir(name)
		if slices.Contains(k.packages, module+in) || in == channelsDir {
			return
		}
		if line := callsRegistry(file, set, "Register"); line > 0 {
			t.Errorf("%s:%d 登记了一种通知渠道，%s 却没引用这个包：主控里没有它", name, line, channelsDir)
		}
		found := k.knowsChannel(file, set)
		if _, excepted := exceptions[name]; excepted {
			needed[name] = len(found) > 0
		} else {
			for _, f := range found {
				t.Errorf("%s:%d 认出是哪一种通知渠道：%s。写进那一种的说明（channel.Description），这里从说明里读", name, f.line, f.what)
			}
		}
		if line := callsRegistry(file, set, registryCalls...); line > 0 {
			asks[in] = name + ":" + strconv.Itoa(line)
		}
		for _, spec := range file.Imports {
			if imported := importedBy(spec); imported == module+channelsDir || slices.Contains(k.packages, imported) {
				registers[in] = true
			}
		}
	})
	for in, where := range asks {
		if !registers[in] {
			t.Errorf("%s 从登记的说明里取东西，%s 却没引用 %s：一种都没登记时什么都认不出", where, in, channelsDir)
		}
	}
	if files < minFiles || len(asks) < minAskPackages {
		t.Fatalf("只看了 %d 个文件、其中 %d 个包用到登记的说明，查的地方或认法不对", files, len(asks))
	}
	for name, why := range exceptions {
		if !needed[name] {
			t.Errorf("%s 里已经不认渠道了：把 exceptions 里的这一行删掉", name)
		}
		if why == "" {
			t.Errorf("%s 没写为什么可以", name)
		}
	}
}

// 认得出来的与不该认的各种写法
func TestKnowsChannel(t *testing.T) {
	const one = module + channelDir + "/slack"
	tests := []struct {
		name    string
		imports string
		body    string
		want    string // 报的那一处里要有的字；空 = 不该报
	}{
		{"按名字分支", ``, `_ = r.Type == "slack"`, `"slack"`},
		{"不等于", ``, `_ = r.Type != "email"`, `"email"`},
		{"switch", ``, `switch r.Type { case "slack": }`, `"slack"`},
		{"按名字列的表", ``, `_ = map[string]int{"email": 1}`, `"email"`},
		{"先起名再比", ``, `const mail = "email"; _ = r.Type == mail`, `"email"`},
		{"不分大小写地比", ``, `_ = strings.EqualFold(r.Type, "Slack")`, `"Slack"`},
		{"看有没有它那一段", ``, `_ = req.Slack != nil`, `Slack != nil`},
		{"看有没有邮件那一段", ``, `if req.Email == nil { }`, `Email == nil`},
		{"取它那一段里的", ``, `_ = req.Slack.WebhookURL`, `Slack.WebhookURL`},
		{"取收件人", ``, `_ = item.Email.ToAddresses`, `Email.ToAddresses`},
		{"用它那一段的结构", ``, `_ = &model.NotifySlackConfig{}`, `NotifySlackConfig`},
		{"引用一种的包", `_ "` + one + `"`, ``, "引用 " + one},
		{"引用登记各种的包", `_ "` + module + channelsDir + `"`, ``, ""},
		{"从说明里读", `"` + module + channelDir + `"`, `d, _ := channel.DescriptionOf(r.Type); _ = d.BodyLimit`, ""},
		{"成员的邮箱", ``, `_ = user.Email == ""; _ = strings.ToLower(user.Email)`, ""},
		{"句子里提到", ``, `_ = "Slack、邮件等"`, ""},
		{"别的名字", ``, `_ = r.Type == "bedrock"`, ""},
	}
	k := known(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, "x.go", "package x\n\nimport (\n\t"+tt.imports+"\n)\n\nfunc f() {\n\t"+tt.body+"\n}\n", 0)
			if err != nil {
				t.Fatal(err)
			}
			got := k.knowsChannel(file, set)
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
