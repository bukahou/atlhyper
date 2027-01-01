package sqlguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strconv"
	"strings"
	"testing"
)

// 是哪一种数据库只由 database.EngineFor 按 MASTER_DB_TYPE 定，因种类而不同的事都问它给的那一套（database.Engine）。
// 别处认出来是 SQLite，换一种时就要多改一处，漏了也不报错。
const (
	storePackage   = "AtlHyper/atlhyper_master/store/database"
	sqlitePackage  = storePackage + "/sqlite"
	enginesPackage = storePackage + "/engines"
	kernelStores   = "github.com/bukahou/akasha/pkg/idp/"
	minKindFiles   = 2000
)

// sqliteDrivers Go 里 SQLite 的驱动，连同它们下面的包
var sqliteDrivers = []string{"modernc.org/sqlite", "github.com/mattn/go-sqlite3", "github.com/glebarez/sqlite", "github.com/glebarez/go-sqlite", "github.com/ncruces/go-sqlite3"}

// kindWatched 看哪几个文件夹
var kindWatched = []string{"atlhyper_master", "atlhyper_station", "atlhyper_agent", "common", "model", "cmd"}

// kindExceptions 可以认 SQLite 的文件夹（末尾带 /）或文件，与为什么
var kindExceptions = map[string]string{
	"atlhyper_master/store/database/sqlite/":                           "SQLite 的那一套就在这里",
	"atlhyper_master/store/database/engines/":                          "程序认得哪几种，在这里引用它们的包",
	"atlhyper_master/store/recurjournal/":                              "复发日志是主库旁边自己的一个 SQLite 文件，主库换成别的数据库它也还是 SQLite",
	"atlhyper_master/store/backup/":                                    "拷的是 SQLite 的库文件；别的数据库不由本程序备份（Engine.KeptInLocalFile）",
	"atlhyper_master/investigate/investigation/casefile/casefiletest/": "只给测试用的包，主控不引用它",
	"atlhyper_station/repository/ch/query/querytest/":                  "只给测试用的包：拿 SQLite 当 ClickHouse 跑查询，站点不碰主库",
	"model/apm/embedded_database.go":                                   "说的是被看着的应用自己用的数据库，不是主库",
}

// knowsSQLite 一个文件里认出是 SQLite 的地方：引用驱动、引用 SQLite 那个包（造它的方言也要先引用）、给身份内核指定 SQLite 的写法、写着 "sqlite" 这个名字
func knowsSQLite(file *ast.File, set *token.FileSet) (out []finding) {
	kernel := map[string]bool{} // 身份内核的存储在这个文件里叫什么
	for _, spec := range file.Imports {
		imported, _ := strconv.Unquote(spec.Path.Value)
		if under(imported, sqlitePackage) {
			out = append(out, finding{set.Position(spec.Pos()).Line, "引用 " + imported})
		}
		for _, driver := range sqliteDrivers {
			if under(imported, driver) {
				out = append(out, finding{set.Position(spec.Pos()).Line, "引用驱动 " + imported})
			}
		}
		if strings.HasPrefix(imported, kernelStores) && path.Base(imported) == "sqlstore" {
			kernel[localName(spec, imported)] = true
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok && s.Sel.Name == "SQLite" {
			if from, ok := s.X.(*ast.Ident); ok && kernel[from.Name] {
				out = append(out, finding{set.Position(s.Pos()).Line, from.Name + ".SQLite"})
			}
		}
		return true
	})
	for _, l := range literals(file, set) {
		if strings.EqualFold(strings.TrimSpace(l.what), "sqlite") {
			out = append(out, finding{l.line, strconv.Quote(l.what)})
		}
	}
	return out
}

func under(imported, parent string) bool {
	return imported == parent || strings.HasPrefix(imported, parent+"/")
}

func localName(spec *ast.ImportSpec, imported string) string {
	if spec.Name != nil {
		return spec.Name.Name
	}
	return path.Base(imported)
}

// enginesUse 一个文件按类型取一套的那一行（没有是 0），与它引没引用登记数据库的那个包
func enginesUse(file *ast.File, set *token.FileSet) (asks int, registers bool) {
	store := ""
	for _, spec := range file.Imports {
		switch imported, _ := strconv.Unquote(spec.Path.Value); imported {
		case storePackage:
			store = localName(spec, imported)
		case enginesPackage:
			registers = true
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok && store != "" && (s.Sel.Name == "EngineFor" || s.Sel.Name == "NewDatabase") {
			if from, ok := s.X.(*ast.Ident); ok && from.Name == store {
				asks = set.Position(s.Pos()).Line
			}
		}
		return true
	})
	return asks, registers
}

func TestEngineKind_DecidedInOnePlace(t *testing.T) {
	files, asking := 0, 0
	needed := map[string]bool{}
	eachProgramFile(t, kindWatched, func(path string, file *ast.File, set *token.FileSet) {
		files++
		found := knowsSQLite(file, set)
		if covered := exceptionFor(path, kindExceptions); covered != "" {
			needed[covered] = needed[covered] || len(found) > 0
			return
		}
		for _, f := range found {
			t.Errorf("%s:%d 认出是 SQLite：%s。是哪一种只由 database.EngineFor 定，要分种类的事在 database.Engine 上加一个方法，这里问它", path, f.line, f.what)
		}
		if asks, registers := enginesUse(file, set); asks > 0 {
			asking++
			if !registers {
				t.Errorf("%s:%d 按类型取数据库，却没引用 %s：一种都没登记时什么类型都打不开", path, asks, enginesPackage)
			}
		}
	})
	if files < minKindFiles || asking == 0 {
		t.Fatalf("只看了 %d 个文件、其中 %d 个按类型取数据库，查的地方或认法不对", files, asking)
	}
	for covered := range kindExceptions {
		if !needed[covered] {
			t.Errorf("%s 里已经不认 SQLite 了：把 kindExceptions 里的这一行删掉", covered)
		}
	}
}

// 认得出来的与不该认的各种写法
func TestKnowsSQLite(t *testing.T) {
	tests := []struct {
		name    string
		imports string
		body    string
		want    string // 报的那一处里要有的字；空 = 不该报
	}{
		{"引用驱动", `_ "modernc.org/sqlite"`, ``, "引用驱动 modernc.org/sqlite"},
		{"引用驱动的错误码", `sqlite3 "modernc.org/sqlite/lib"`, ``, "引用驱动 modernc.org/sqlite/lib"},
		{"另一个驱动", `_ "github.com/mattn/go-sqlite3"`, ``, "引用驱动"},
		{"造方言", `"` + sqlitePackage + `"`, `_ = sqlite.NewDialect()`, "引用 " + sqlitePackage},
		{"开文件", `"` + sqlitePackage + `/sqliteconn"`, `_, _ = sqliteconn.OpenFile("x")`, "sqliteconn"},
		{"本地账号的写法", `"` + kernelStores + `localaccount/sqlstore"`, `_ = sqlstore.SQLite`, "sqlstore.SQLite"},
		{"外部程序的写法、换了名字", `programs "` + kernelStores + `store/sqlstore"`, `_ = programs.SQLite`, "programs.SQLite"},
		{"按名字分支", ``, `_ = kind == "sqlite"`, `"sqlite"`},
		{"直接打开", `"database/sql"`, `_, _ = sql.Open("sqlite", ":memory:")`, `"sqlite"`},
		{"放接口的包", `"` + storePackage + `"`, `_ = database.ErrNotWritable`, ""},
		{"登记数据库的包", `_ "` + enginesPackage + `"`, ``, ""},
		{"身份内核的别的名字", `"` + kernelStores + `store/sqlstore"`, `_ = sqlstore.ComponentMCPAccess`, ""},
		{"别的包里叫这个名字的", `"example.com/other"`, `_ = other.SQLite`, ""},
		{"句子里提到", ``, `_ = "备份与还原只支持 sqlite"`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, "x.go", "package x\n\nimport (\n\t"+tt.imports+"\n)\n\ntype row struct {\n\tKind string `envDefault:\"sqlite\"`\n}\n\nfunc f() {\n\t"+tt.body+"\n}\n", 0)
			if err != nil {
				t.Fatal(err)
			}
			got := knowsSQLite(file, set)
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
