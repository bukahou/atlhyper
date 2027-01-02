package sqlguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// unportable 不该出现在 portable 里的写法，与为什么。只认得出常用的这些；要全面地看，得把语句交给 PostgreSQL 与 TiDB 的解析器
var unportable = []struct {
	why     string
	pattern *regexp.Regexp
}{
	{"ON CONFLICT：MySQL 写成 ON DUPLICATE KEY", regexp.MustCompile(`\bON CONFLICT\b`)},
	{"INSERT OR …：只有 SQLite 认", regexp.MustCompile(`\bINSERT OR\b`)},
	{"RETURNING：MySQL 没有", regexp.MustCompile(`\bRETURNING\b`)},
	{"GLOB：只有 SQLite 认", regexp.MustCompile(`\bGLOB\b`)},
	{"LIKE：大小写算不算一样，几家不同", regexp.MustCompile(`\bLIKE\b`)},
	{"取 JSON 的函数：几家各有各的", regexp.MustCompile(`\bjson_\w+\s*\(|->`)},
	{"SQLite 的函数", regexp.MustCompile(`(?i)\b(strftime|datetime|julianday|unixepoch|ifnull|printf|instr|typeof|iif|group_concat|length)\s*\(`)},
	{"一行里取大小 MAX(a, b)：另两家是 GREATEST、LEAST", regexp.MustCompile(`(?i)\b(max|min)\s*\((?:[^()]|\((?:[^()]|\([^()]*\))*\))*,`)},
	{"||：MySQL 里是「或」", regexp.MustCompile(`\|\|`)},
	{"CAST … AS TEXT：MySQL 要写 CHAR", regexp.MustCompile(`\bAS (TEXT|INTEGER)\)`)},
	{"key、trigger 是 MySQL 的保留字", regexp.MustCompile(`(?:^|[\s(.,])(key|trigger)(?:\s*(?:,|=|<|>|\)|$)|\s+(?:IN|IS|ASC|DESC)\b)`)},
	{"INSERT … SELECT ?：PostgreSQL 认不出参数的类型", regexp.MustCompile(`\bINSERT INTO\b[^?]*\bSELECT \?`)},
	{"IN (SELECT … LIMIT)：MySQL 不收", regexp.MustCompile(`\bIN\s*\(\s*SELECT\b[^)]*\bLIMIT\b`)},
	{"rowid、PRAGMA：只有 SQLite 有", regexp.MustCompile(`(?i)\browid\b|\bPRAGMA\b`)},
}

var changedTable = regexp.MustCompile(`^\s*(?:UPDATE|DELETE FROM|INSERT INTO)\s+(\w+)`)

// unportableIn 一个文件里几种数据库写法不一样的语句
func unportableIn(file *ast.File, set *token.FileSet) (out []finding) {
	for _, l := range literals(file, set) {
		for _, u := range unportable {
			if u.pattern.MatchString(l.what) {
				out = append(out, finding{l.line, u.why})
			}
		}
		if m := changedTable.FindStringSubmatchIndex(l.what); m != nil &&
			regexp.MustCompile(`\b(FROM|JOIN)\s+`+l.what[m[2]:m[3]]+`\b`).MatchString(l.what[m[1]:]) {
			out = append(out, finding{l.line, "改的表又在子查询里读：MySQL 不收"})
		}
	}
	return out
}

func TestPortable_OnlySharedSyntax(t *testing.T) {
	statements := 0
	eachProgramFile(t, []string{strings.TrimSuffix(portableDir, "/")}, func(path string, file *ast.File, set *token.FileSet) {
		for _, l := range literals(file, set) {
			if statement.MatchString(l.what) {
				statements++
			}
		}
		for _, f := range unportableIn(file, set) {
			t.Errorf("%s:%d 不是几种数据库都一样的写法：%s。换成都认的写法，或把这个方法放进各种数据库自己的文件夹（%s、%s）", path, f.line, f.what, sqliteDir, mysqlDir)
		}
	})
	if statements < minPortableStatements {
		t.Fatalf("在 %s 里认出 %d 句，查的地方或认法不对", portableDir, statements)
	}
}

// minPortableStatements 文件夹对不上时什么都查不到；认出来的低于这个数就算没查成
const minPortableStatements = 250

func TestUnportable_Recognizes(t *testing.T) {
	for _, c := range []struct{ sql, want string }{
		{"INSERT INTO t (a) VALUES (?) ON CONFLICT(a) DO NOTHING", "ON CONFLICT"},
		{"INSERT OR REPLACE INTO t (a) VALUES (?)", "INSERT OR"},
		{"DELETE FROM t WHERE a = ? RETURNING a", "RETURNING"},
		{"SELECT a FROM t WHERE a GLOB ?", "GLOB"},
		{"SELECT json_extract(a, '$.b') FROM t", "JSON"},
		{"SELECT strftime('%H', a) FROM t", "SQLite 的函数"},
		{"UPDATE t SET a = MAX(a, COALESCE(?, 0)) WHERE id = ?", "MAX(a, b)"},
		{"SELECT a || b FROM t", "||"},
		{"SELECT a FROM t WHERE b = CAST(? AS TEXT)", "CAST"},
		{"SELECT key, value FROM settings", "保留字"},
		{"INSERT INTO t (a) SELECT ? WHERE 1 = 1", "认不出参数"},
		{"DELETE FROM t WHERE id IN (SELECT id FROM u ORDER BY id LIMIT ?)", "LIMIT"},
		{"DELETE FROM t WHERE id NOT IN (SELECT MAX(id) FROM t GROUP BY a)", "改的表"},
		{"INSERT INTO t (a, n) VALUES (?, (SELECT COUNT(*) FROM t))", "改的表"},
		{"SELECT MAX(a), COUNT(*) FROM t GROUP BY b", ""},
		{"SELECT t.key_id, api_key FROM t WHERE trigger_kind = ?", ""},
		{"UPDATE t SET a = COALESCE(a, ?) WHERE id IN (SELECT t_id FROM u)", ""},
	} {
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, "x.go", "package x\nconst q = `"+c.sql+"`", 0)
		if err != nil {
			t.Fatal(err)
		}
		found := unportableIn(file, set)
		hit := slices.ContainsFunc(found, func(f finding) bool { return strings.Contains(f.what, c.want) })
		if c.want == "" && len(found) > 0 || c.want != "" && !hit {
			t.Errorf("%s：报了 %v，应为 %q", c.sql, found, c.want)
		}
	}
}
