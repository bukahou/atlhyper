// Package sqlguard 只有测试：发给主库的 SQL 只写在方言里，换一种数据库时只要另写一份方言。方言分两处：
// 几种数据库写出来一样的在 atlhyper_master/store/database/portable，不一样的各在各的文件夹：atlhyper_master/store/database/sqlite、atlhyper_master/store/database/mysql。
//
//   - 放接口的包与仓库层（atlhyper_master/store/database 下面除了方言）：不许有 SQL，连拼语句用的一小段也不许，语句向方言要
//   - 主控的其余各包、common、model、cmd：不许写 SQL，也不许直接拿连接执行，要读写就经仓库
//
// 是哪一种数据库也只在一处定，见 engine_kind_test.go。
//
// 站点与 Agent 不在这里：它们不碰主库，站点的 SQL 是查 ClickHouse 与被看着的数据库的。
package sqlguard

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	repoRoot    = "../.."
	storeDir    = "atlhyper_master/store/database/"
	portableDir = storeDir + "portable/"
	sqliteDir   = storeDir + "sqlite/"
	mysqlDir    = storeDir + "mysql/"
)

// dialectDirs 方言在哪：写 SQL 的地方只有这几处
var dialectDirs = []string{portableDir, sqliteDir, mysqlDir}

func inDialect(path string) bool {
	return slices.ContainsFunc(dialectDirs, func(dir string) bool { return strings.HasPrefix(path, dir) })
}

// watched 看哪几个文件夹
var watched = []string{"atlhyper_master", "common", "model", "cmd"}

// exceptions 允许自己写 SQL 的文件夹（末尾带 /）或文件，与为什么
var exceptions = map[string]string{
	"atlhyper_master/store/recurjournal/":                   "SQLite 的那一套的复发日志不在主库里：主库旁边自己的一个文件，别的数据库不用它",
	"atlhyper_master/store/backup/":                         "问的是备份出来的那个 SQLite 文件，不是主库",
	"atlhyper_master/store/database/databasetest/refuse.go": "只给测试用的包：用触发器让某张表写不成，几种数据库认的是同一句，主控不引用它",
	"atlhyper_master/auth/localaccounts/localaccountstest/": "只给测试用的包：往身份内核的表里放一个占位的口令，主控不引用它",
}

// 文件夹对不上时什么都查不到，也就什么都不报；低于这几个数就算没查成
const (
	minFiles             = 1500
	minStoreFiles        = 150
	minDialectStatements = 400
)

var (
	// statement 一句 SQL 的开头。SELECT 只认全大写或全小写，英文句子开头的 Select 不算
	statement = regexp.MustCompile(`^[\s(]*(SELECT\s|select\s(?s:.*)\sfrom\s` +
		`|(?i:INSERT\s+(OR\s+\w+\s+)?INTO\s|REPLACE\s+INTO\s|UPDATE\s+\w+\s+SET\s|DELETE\s+FROM\s|PRAGMA\s+\w` +
		`|(CREATE|ALTER|DROP)\s+((TEMP|TEMPORARY|UNIQUE|VIRTUAL)\s+)?(TABLE|INDEX|VIEW|TRIGGER)\s` +
		`|WITH\s+(RECURSIVE\s+)?\w+\s*(\([^)]*\)\s*)?AS\s*\())`)
	// fragment 拼语句用的一小段
	fragment = regexp.MustCompile(`\b(SELECT|FROM|WHERE|JOIN|HAVING|VALUES|LIMIT|OFFSET|COALESCE|GLOB|LIKE|BETWEEN)\b` +
		`|\b(GROUP|ORDER) BY\b|\bON CONFLICT\b|\bIS (NOT )?NULL\b|\b(IN|EXISTS) ?\(|^\s*(AND|OR|NOT|SET|ASC|DESC)\s|\s(AND|OR|ASC|DESC)\s*$` +
		`|(=|<|>)\s*\?|\?\s*,\s*\?|^\s*\?\s*,?\s*$`)
)

// executors 直接对连接、事务执行的方法。Query 不在里面：网址与 GraphQL 也有叫这个名字的，它要的语句由 statement 认出来
var executors = []string{"Exec", "ExecContext", "QueryContext", "QueryRow", "QueryRowContext", "Prepare", "PrepareContext"}

// finding 一处：在哪一行、写的是什么
type finding struct {
	line int
	what string
}

// literals 一个文件里的字符串；+ 连着的算一段，中间不是字面量的写成 x。引用段与结构体标签不算
func literals(file *ast.File, set *token.FileSet) (out []finding) {
	done := map[ast.Node]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.Field:
			if n.Tag != nil {
				done[n.Tag] = true
			}
		case ast.Expr:
			if done[n] {
				return true
			}
			if text, ok := joined(n, done); ok {
				out = append(out, finding{set.Position(n.Pos()).Line, text})
			}
		}
		return true
	})
	return out
}

// joined 把一段拼接连成一个字符串；里面没有字面量时 ok 为假
func joined(n ast.Expr, done map[ast.Node]bool) (text string, ok bool) {
	switch n := n.(type) {
	case *ast.BinaryExpr:
		if n.Op != token.ADD {
			return "x", false
		}
		done[n] = true
		left, a := joined(n.X, done)
		right, b := joined(n.Y, done)
		return left + right, a || b
	case *ast.BasicLit:
		if n.Kind != token.STRING {
			return "x", false
		}
		done[n] = true
		text, err := strconv.Unquote(n.Value)
		return text, err == nil
	}
	return "x", false
}

// executions 一个文件里直接执行语句的地方
func executions(file *ast.File, set *token.FileSet) (out []finding) {
	ast.Inspect(file, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if method, ok := call.Fun.(*ast.SelectorExpr); ok && len(call.Args) > 0 && slices.Contains(executors, method.Sel.Name) {
				out = append(out, finding{set.Position(call.Pos()).Line, "." + method.Sel.Name + "(…)"})
			}
		}
		return true
	})
	return out
}

// violations 一个文件里不合规则的地方；path 从仓根写起
func violations(path string, file *ast.File, set *token.FileSet) (out []finding) {
	if inDialect(path) {
		return nil
	}
	inStore := strings.HasPrefix(path, storeDir)
	for _, l := range literals(file, set) {
		if statement.MatchString(l.what) || inStore && fragment.MatchString(l.what) {
			out = append(out, l)
		}
	}
	if !inStore { // 仓库层就是执行语句的地方
		out = append(out, executions(file, set)...)
	}
	return out
}

// advice 怎么办
func advice(path string) string {
	if strings.HasPrefix(path, storeDir) {
		return "语句写在 " + portableDir + "（几种数据库写法一样的），或 " + sqliteDir + "、" + mysqlDir + "（各写各的），在 " + storeDir + "interfaces_*.go 那张表的方言接口里加一个方法，仓库层向方言要"
	}
	return "在 " + storeDir + " 给那张表的仓库加一个方法（语句写在方言里），这里调仓库"
}

func exceptionFor(path string, exceptions map[string]string) string {
	for covered := range exceptions {
		if path == covered || strings.HasSuffix(covered, "/") && strings.HasPrefix(path, covered) {
			return covered
		}
	}
	return ""
}

// eachProgramFile dirs 下面不带测试的每一个 Go 文件；path 从仓根写起
func eachProgramFile(t *testing.T, dirs []string, look func(path string, file *ast.File, set *token.FileSet)) {
	t.Helper()
	for _, dir := range dirs {
		err := filepath.WalkDir(filepath.Join(repoRoot, dir), func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && entry.Name() == "testdata" {
				return filepath.SkipDir
			}
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(repoRoot, name)
			if err != nil {
				return err
			}
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, name, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			look(filepath.ToSlash(rel), file, set)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestSQL_OnlyInDialect(t *testing.T) {
	files, storeFiles, dialectStatements := 0, 0, 0
	needed := map[string]bool{}
	eachProgramFile(t, watched, func(path string, file *ast.File, set *token.FileSet) {
		files++
		if inDialect(path) {
			for _, l := range literals(file, set) {
				if statement.MatchString(l.what) {
					dialectStatements++
				}
			}
		} else if strings.HasPrefix(path, storeDir) {
			storeFiles++
		}
		found := violations(path, file, set)
		if covered := exceptionFor(path, exceptions); covered != "" {
			needed[covered] = needed[covered] || len(found) > 0
			return
		}
		for _, f := range found {
			t.Errorf("%s:%d 写了 SQL：%s。%s", path, f.line, shorten(f.what), advice(path))
		}
	})
	if files < minFiles || storeFiles < minStoreFiles || dialectStatements < minDialectStatements {
		t.Fatalf("只看了 %d 个文件（其中放接口的包与仓库层 %d 个）、在方言里认出 %d 句，查的地方或认法不对", files, storeFiles, dialectStatements)
	}
	for covered := range exceptions {
		if !needed[covered] {
			t.Errorf("%s 里已经没有 SQL 了：把 exceptions 里的这一行删掉", covered)
		}
	}
}

func shorten(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > 80 {
		text = string(runes[:80]) + "…"
	}
	return fmt.Sprintf("%q", text)
}
