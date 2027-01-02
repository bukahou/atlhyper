package mysql

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database/mysql/mysqltest"
	"AtlHyper/atlhyper_master/store/database/mysql/schema"
)

// oneSequence 自增的表建表时都要带的一项。TiDB 默认每个节点各领一段号来发，别的节点上后写的那一行，号可能比先写的小；
// 带上它，几个节点一起往上数。MySQL 当它是注释。建好的表改不成它，所以新加的表也要一开始就带上
const oneSequence = `/*T![auto_id_cache] AUTO_ID_CACHE 1 */`

// schemaStatements 表结构文件里的每一句，按执行的次序
func schemaStatements(t *testing.T) []string {
	t.Helper()
	files, err := fs.Glob(schema.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, file := range files {
		raw, err := schema.FS.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range strings.Split(string(raw), ";\n") {
			if statement = strings.TrimSpace(statement); statement != "" {
				out = append(out, statement)
			}
		}
	}
	return out
}

func TestSchema_LaterRowsGetLargerIDs(t *testing.T) {
	counting := 0
	for _, statement := range schemaStatements(t) {
		if !strings.Contains(statement, "AUTO_INCREMENT") {
			continue
		}
		counting++
		if !strings.HasSuffix(statement, oneSequence) {
			name, _, _ := strings.Cut(statement[strings.Index(statement, "CREATE TABLE"):], "(")
			t.Errorf("这张表有自增的号，末尾要带上 %s：%s", oneSequence, name)
		}
	}
	if counting < 26 {
		t.Errorf("只认出 %d 张自增的表", counting)
	}
}

// 表结构的每一句服务端都照单全收：没有一句带着警告（认不得的写法、被改掉的类型都只给警告）
func TestSchema_AcceptedWithoutWarnings(t *testing.T) {
	_, db := openEmpty(t)
	ctx := context.Background()
	conn, err := db.Conn(ctx) // 警告跟着连接走
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, statement := range schemaStatements(t) {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%v：%s", err, statement)
		}
		rows, err := conn.QueryContext(ctx, `SHOW WARNINGS`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var level, message string
			var code int
			if err := rows.Scan(&level, &code, &message); err != nil {
				t.Fatal(err)
			}
			t.Errorf("%s %d %s：%s", level, code, message, statement)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		_ = rows.Close()
	}
}

// 那一项在服务端真的生效：每张自增的表，TiDB 自己写出来的建表语句里都有它
func TestSchema_TiDBKeepsOneSequence(t *testing.T) {
	_, db := openEmpty(t)
	if !mysqltest.IsTiDB(t, db.DB) {
		t.Skip("MySQL 只有一处在发号，后写的本来就更大，也没有这一项")
	}
	if err := migrate(db.DB); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT table_name FROM information_schema.columns WHERE table_schema = DATABASE() AND extra LIKE '%auto_increment%'
		AND table_name NOT LIKE 'idp_%' AND table_name <> 'goose_db_version'`) // 身份内核与 goose 自己建的，它们不靠号的大小
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, table)
	}
	if err := rows.Err(); err != nil || len(tables) < 26 {
		t.Fatalf("只读出 %d 张自增的表（%v）", len(tables), err)
	}
	for _, table := range tables {
		var name, created string
		if err := db.QueryRow("SHOW CREATE TABLE `"+table+"`").Scan(&name, &created); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(created, "AUTO_ID_CACHE=1 ") {
			t.Errorf("%s 没有这一项：…%s", table, created[strings.LastIndex(created, ")"):])
		}
	}
}
