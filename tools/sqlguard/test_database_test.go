package sqlguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// 测试用的库只从 databasetest 拿：用哪一种由一个环境变量定，同一组测试换一种数据库能再跑一遍。
// 哪条测试自己开 SQLite、自己造它的方言，换一种时那条就测不到新的那种，也不报错。
const (
	testDatabasePackage = storePackage + "/databasetest"
	sqliteTestPackage   = sqlitePackage + "/sqlitetest"
	minTestFiles        = 800
	minAskingTests      = 60
)

// testsAboutSQLite 测的就是 SQLite 的那几处（末尾带 / 的是文件夹），与为什么
var testsAboutSQLite = map[string]string{
	storeDir + "sqlite/":            "SQLite 的那一套自己的测试",
	storeDir + "engine_test.go":     "登记与取用数据库的测试：SQLite 是被登记的那一种",
	mysqlDir:                        "两边的表与列要一样，拿 SQLite 的来对",
	"atlhyper_master/store/backup/": "拷的是 SQLite 的库文件",
}

// ownSQLite 一个测试文件里自己开 SQLite 的地方：引用它的方言、从 sqlitetest 拿平常的库、按类型 "sqlite" 打开。
// sqlitetest 里别的几样（放在指定的文件里、退回旧版本、占住写锁）是 SQLite 才有的事，可以用
func ownSQLite(file *ast.File, set *token.FileSet) (out []finding) {
	sqliteTest, store := "", ""
	for _, spec := range file.Imports {
		switch imported, _ := strconv.Unquote(spec.Path.Value); imported {
		case sqlitePackage:
			out = append(out, finding{set.Position(spec.Pos()).Line, "引用 " + imported})
		case sqliteTestPackage:
			sqliteTest = localName(spec, imported)
		case storePackage:
			store = localName(spec, imported)
		}
	}
	from := func(e ast.Expr, pkg string) string {
		if s, ok := e.(*ast.SelectorExpr); ok && pkg != "" {
			if x, ok := s.X.(*ast.Ident); ok && x.Name == pkg {
				return s.Sel.Name
			}
		}
		return ""
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if name := from(n.Fun, sqliteTest); name == "Open" || name == "Empty" {
				out = append(out, finding{set.Position(n.Pos()).Line, "sqlitetest." + name})
			}
		case *ast.CompositeLit:
			if from(n.Type, store) != "Config" {
				return true
			}
			for _, e := range n.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if v, ok := kv.Value.(*ast.BasicLit); ok && v.Value == `"sqlite"` {
						out = append(out, finding{set.Position(v.Pos()).Line, "按类型 sqlite 打开"})
					}
				}
			}
		}
		return true
	})
	return out
}

func TestTestDatabase_FromOnePlace(t *testing.T) {
	files, asking := 0, 0
	needed := map[string]bool{}
	for _, dir := range []string{"atlhyper_master", "tools"} {
		err := filepath.WalkDir(filepath.Join(repoRoot, dir), func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".go") {
				return err
			}
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, name, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			// 测试，与只给测试用的包
			if !strings.HasSuffix(name, "_test.go") && !strings.HasSuffix(file.Name.Name, "test") {
				return nil
			}
			files++
			for _, spec := range file.Imports {
				if spec.Path.Value == strconv.Quote(testDatabasePackage) {
					asking++
				}
			}
			rel, err := filepath.Rel(repoRoot, name)
			if err != nil {
				return err
			}
			found := ownSQLite(file, set)
			if covered := exceptionFor(filepath.ToSlash(rel), testsAboutSQLite); covered != "" {
				needed[covered] = needed[covered] || len(found) > 0
				return nil
			}
			for _, f := range found {
				t.Errorf("%s:%d %s：测试用的库从 databasetest 拿（Open，或要自己打开、关上再打开的用 Empty），方言用 db.Engine.Dialect()", filepath.ToSlash(rel), f.line, f.what)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < minTestFiles || asking < minAskingTests {
		t.Fatalf("只看了 %d 个测试文件、其中 %d 个从 databasetest 拿库，查的地方或认法不对", files, asking)
	}
	for covered := range testsAboutSQLite {
		if !needed[covered] {
			t.Errorf("%s 里已经不自己开 SQLite 了：把 testsAboutSQLite 里的这一行删掉", covered)
		}
	}
}

// 认得出来的与不该认的各种写法
func TestOwnSQLite(t *testing.T) {
	for _, tt := range []struct{ name, imports, body, want string }{
		{"造方言", `"` + sqlitePackage + `"`, `_ = sqlite.NewDialect()`, "引用 " + sqlitePackage},
		{"只为登记而引用", `_ "` + sqlitePackage + `"`, ``, "引用 " + sqlitePackage},
		{"平常的库", `"` + sqliteTestPackage + `"`, `_ = sqlitetest.Open(nil)`, "sqlitetest.Open"},
		{"平常的库、换了名字", `st "` + sqliteTestPackage + `"`, `_ = st.Empty(nil)`, "sqlitetest.Empty"},
		{"自己打开", `"` + storePackage + `"`, `_, _ = database.NewDatabase(database.Config{Type: "sqlite", Path: "x"})`, "按类型 sqlite 打开"},
		{"占住写锁", `"` + sqliteTestPackage + `"`, `_ = sqlitetest.HoldWriteLock(nil, nil)`, ""},
		{"放在指定的文件里", `"` + sqliteTestPackage + `"`, `_ = sqlitetest.OpenAt(nil, "x")`, ""},
		{"从一处拿", `"` + testDatabasePackage + `"`, `_ = databasetest.Open(nil)`, ""},
		{"别的包的配置", `"example.com/other"`, `_ = other.Config{Type: "sqlite"}`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, "x_test.go", "package x\n\nimport (\n\t"+tt.imports+"\n)\n\nfunc f() {\n\t"+tt.body+"\n}\n", 0)
			if err != nil {
				t.Fatal(err)
			}
			got := ownSQLite(file, set)
			if (tt.want == "") != (len(got) == 0) || (tt.want != "" && !strings.Contains(got[0].what, tt.want)) {
				t.Errorf("报的是 %v，应是 %q", got, tt.want)
			}
		})
	}
}
