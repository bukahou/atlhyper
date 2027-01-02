package databasetest

import (
	"fmt"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

// RefuseWrites 让 table 上的 event（INSERT 或 UPDATE）在 when 成立时写不成，调 lift 之后恢复。
// when 里用 NEW 取新的那一行，要几种数据库都认；空 = 总是。一个库里同一时刻只用一个。
//
// 触发器里往一张什么都不收的表写：直接报错的写法各种数据库不一样（SQLite 的 RAISE、MySQL 的 SIGNAL）
func RefuseWrites(t testing.TB, db *database.DB, event, table, when string) (lift func()) {
	t.Helper()
	exec := func(statement string) {
		t.Helper()
		if _, err := db.Conn.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if when == "" {
		when = "1 = 1"
	}
	exec(`CREATE TABLE IF NOT EXISTS nothing_allowed (refused BIGINT NOT NULL, CHECK (refused > 0))`)
	exec(fmt.Sprintf(`CREATE TRIGGER refuse_writes BEFORE %s ON %s FOR EACH ROW BEGIN INSERT INTO nothing_allowed (refused) SELECT 0 WHERE %s; END`, event, table, when))
	return func() {
		t.Helper()
		exec(`DROP TRIGGER refuse_writes`)
	}
}
