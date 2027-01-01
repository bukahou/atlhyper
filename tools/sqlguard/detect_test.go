package sqlguard

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// 认得出来的与不该认的各种写法
func TestViolations(t *testing.T) {
	const repo, elsewhere = storeDir + "repo/event.go", "atlhyper_master/auth/session/session.go"
	tests := []struct {
		name string
		path string
		body string // 函数体
		want string // 报的那一处里要有的字；空 = 不该报
	}{
		{"仓库里一整句", repo, `_ = "SELECT id FROM notify_rules"`, "SELECT id"},
		{"仓库里拼起来的一句", repo, "_ = `SELECT ` + columns + ` FROM t`", "SELECT x FROM t"},
		{"仓库里一段条件", repo, `_ = "started_at >= ?"`, "started_at"},
		{"仓库里一段排序", repo, `_ = " ORDER BY " + order`, "ORDER BY"},
		{"仓库里连条件的", repo, `_ = strings.Join(conditions, " AND ")`, "AND"},
		{"仓库里的占位符", repo, `_ = strings.Repeat("?,", n)`, "?,"},
		{"仓库里 Sprintf 的", repo, `_ = fmt.Sprintf(" LIMIT %d", n)`, "LIMIT"},
		{"仓库执行方言给的", repo, `_, _ = db.ExecContext(ctx, query, args...)`, ""},
		{"仓库里的报错", repo, `_ = fmt.Errorf("删 %s 的镜像: %w", key, err)`, ""},
		{"放接口的包", storeDir + "errors.go", `_ = "DELETE FROM t"`, "DELETE FROM"},
		{"方言", sqliteDir + "event.go", `_ = "DELETE FROM t WHERE id = ?"`, ""},
		{"方言里几种数据库写法一样的", portableDir + "event.go", `_ = "DELETE FROM t WHERE id = ?"`, ""},
		{"别处一整句", elsewhere, "_ = `\n\t\tDELETE FROM sessions`", "DELETE FROM"},
		{"别处全小写的", elsewhere, `_ = "select id from users"`, "select id"},
		{"别处插入", elsewhere, `_ = "INSERT OR IGNORE INTO t (a) VALUES (?)"`, "INSERT OR IGNORE"},
		{"别处改", elsewhere, `_ = "UPDATE users SET name = ?"`, "UPDATE users"},
		{"别处建表", elsewhere, `_ = "CREATE TABLE IF NOT EXISTS t (a)"`, "CREATE TABLE"},
		{"别处先起名再查", elsewhere, `_ = "WITH RECURSIVE i(n) AS (SELECT 1)"`, "WITH RECURSIVE"},
		{"别处执行传进来的语句", elsewhere, `_, _ = db.ExecContext(ctx, query)`, ".ExecContext(…)"},
		{"别处读一行", elsewhere, `_ = db.QueryRow(query).Scan(&n)`, ".QueryRow(…)"},
		{"别处取网址的参数", elsewhere, `_ = r.URL.Query().Get("where")`, ""},
		{"别处的英文句子", elsewhere, `_ = "Select a cluster from the list"`, ""},
		{"别处的建只读账号的命令", elsewhere, `_ = "CREATE USER reader WITH PASSWORD 'x'"`, ""},
		{"别处带问号的", elsewhere, `_ = "/connect?" + query`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, "x.go", "package x\n\nimport \"database/sql\"\n\ntype row struct {\n\tID int `db:\"SELECT id FROM t\"`\n}\n\nfunc f() {\n\t"+tt.body+"\n}\n", 0)
			if err != nil {
				t.Fatal(err)
			}
			got := violations(tt.path, file, set)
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
