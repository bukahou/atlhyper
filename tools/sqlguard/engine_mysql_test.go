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

// 主库是 MySQL 的那一套也只在一处（同 engine_kind_test.go）。"mysql" 这个名字不查：被看着的应用也用 MySQL，别处说的多半是它们的
const (
	mysqlPackage = storePackage + "/mysql"
	mysqlDriver  = "github.com/go-sql-driver/mysql"
)

// mysqlWatched 站点的中间件读取用同一个驱动去连别人的 MySQL，不在内
var mysqlWatched = []string{"atlhyper_master", "common", "model", "cmd"}

// mysqlExceptions 可以认 MySQL 的文件夹，与为什么
var mysqlExceptions = map[string]string{
	mysqlDir:                   "MySQL 的那一套就在这里",
	storeDir + "engines/":      "登记：引用那个包，程序才认得这一种",
	storeDir + "databasetest/": "测试用的库：这一种怎么给测试用",
}

// knowsMySQL 一个文件里认出主库是 MySQL 的地方：引用驱动、引用 MySQL 那个包、给身份内核指定 MySQL 的写法
func knowsMySQL(file *ast.File, set *token.FileSet) (out []finding) {
	kernel := map[string]bool{}
	for _, spec := range file.Imports {
		imported, _ := strconv.Unquote(spec.Path.Value)
		if under(imported, mysqlPackage) || under(imported, mysqlDriver) {
			out = append(out, finding{set.Position(spec.Pos()).Line, "引用 " + imported})
		}
		if strings.HasPrefix(imported, kernelStores) && path.Base(imported) == "sqlstore" {
			kernel[localName(spec, imported)] = true
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok && s.Sel.Name == "MySQL" {
			if from, ok := s.X.(*ast.Ident); ok && kernel[from.Name] {
				out = append(out, finding{set.Position(s.Pos()).Line, from.Name + ".MySQL"})
			}
		}
		return true
	})
	return out
}

func TestMySQL_KnownInOnePlace(t *testing.T) {
	files := 0
	needed := map[string]bool{}
	eachProgramFile(t, mysqlWatched, func(path string, file *ast.File, set *token.FileSet) {
		files++
		found := knowsMySQL(file, set)
		if covered := exceptionFor(path, mysqlExceptions); covered != "" {
			needed[covered] = needed[covered] || len(found) > 0
			return
		}
		for _, f := range found {
			t.Errorf("%s:%d 认出主库是 MySQL：%s。是哪一种只由 database.EngineFor 定，要分种类的事在 database.Engine 上加一个方法，这里问它", path, f.line, f.what)
		}
	})
	if files < 1000 {
		t.Fatalf("只看了 %d 个文件，查的地方不对", files)
	}
	for covered := range mysqlExceptions {
		if !needed[covered] {
			t.Errorf("%s 里已经不认 MySQL 了：把 mysqlExceptions 里的这一行删掉", covered)
		}
	}
}

func TestKnowsMySQL(t *testing.T) {
	for body, want := range map[string]int{
		`import _ "` + mysqlDriver + `"`:                                      1,
		`import "` + mysqlPackage + `/mysqltest"`:                             1,
		`import s "` + kernelStores + `store/sqlstore"; var _ = s.MySQL`:      1,
		`import s "` + kernelStores + `store/sqlstore"; var _ = s.SQLite`:     0,
		`import "example.com/other"; var _ = other.MySQL; var kind = "mysql"`: 0,
	} {
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, "x.go", "package x\n"+body, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := knowsMySQL(file, set); len(got) != want {
			t.Errorf("%s：应报 %d 处，报的是 %v", body, want, got)
		}
	}
}
