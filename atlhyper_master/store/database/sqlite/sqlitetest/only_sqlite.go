package sqlitetest

import (
	"database/sql"
	"testing"

	sqlitedriver "modernc.org/sqlite"
)

// OnlySQLite 这条测试说的是 SQLite 才有的事：整组测试换成别的数据库跑时跳过它（平常跑的那一遍里有它）
func OnlySQLite(t testing.TB, conn *sql.DB) {
	t.Helper()
	if !isSQLite(conn) {
		t.Skipf("只有 SQLite 才有这回事，这个库的驱动是 %T", conn.Driver())
	}
}

func isSQLite(conn *sql.DB) bool {
	_, is := conn.Driver().(*sqlitedriver.Driver)
	return is
}
