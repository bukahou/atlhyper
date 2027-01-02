package sqlitetest

import (
	"database/sql"
	"testing"
)

// IgnoreInserts 往 table 里加一行时悄悄不加：影响 0 行、也不报错。when 里用 NEW 取新的那一行，空 = 总是。
// 只有 SQLite 的触发器做得到（RAISE(IGNORE)）；要的是写不成、报错的，用 databasetest.RefuseWrites
func IgnoreInserts(t testing.TB, conn *sql.DB, table, when string) {
	t.Helper()
	OnlySQLite(t, conn)
	if when != "" {
		when = "WHEN " + when
	}
	if _, err := conn.Exec(`CREATE TRIGGER ignore_inserts BEFORE INSERT ON ` + table + ` ` + when + ` BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
}
