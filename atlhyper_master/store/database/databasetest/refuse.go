package databasetest

import (
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/mysql/mysqltest"
)

const refusal = "refuse_writes"

// RefuseWrites 让 table 上的 event（INSERT 或 UPDATE）在 when 成立时写不成，调 lift 之后恢复。
// when 里用 NEW 取写成之后的那一行，要几种数据库都认，库里已有的行都不能是这个样子；
// 加一行的可以空着，空 = 总是。一个库里同一时刻只用一个
func RefuseWrites(t testing.TB, db *database.DB, event, table, when string) (lift func()) {
	t.Helper()
	if when == "" && event != "INSERT" {
		t.Fatal("改一行的要写明 when：库里已有的行不一定改不得")
	}
	return chosen(t).refuseWrites(t, db, event, table, when)
}

func run(t testing.TB, db *database.DB, statement string) {
	t.Helper()
	if _, err := db.Conn.Exec(statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

// refuseByTrigger 触发器里往一张什么都不收的表写
func refuseByTrigger(t testing.TB, db *database.DB, event, table, when string) (lift func()) {
	t.Helper()
	if when == "" {
		when = "1 = 1"
	}
	run(t, db, `CREATE TABLE IF NOT EXISTS nothing_allowed (refused BIGINT NOT NULL, CHECK (refused > 0))`)
	run(t, db, fmt.Sprintf(`CREATE TRIGGER %s BEFORE %s ON %s FOR EACH ROW BEGIN INSERT INTO nothing_allowed (refused) SELECT 0 WHERE %s; END`, refusal, event, table, when))
	return func() {
		t.Helper()
		run(t, db, `DROP TRIGGER `+refusal)
	}
}

// refuseByConstraint 在表上加一条过不去的约束：TiDB 没有触发器。总是写不成的加一列不许空、又没有默认值的
func refuseByConstraint(t testing.TB, db *database.DB, _, table, when string) (lift func()) {
	t.Helper()
	add, drop := `ADD COLUMN `+refusal+` BIGINT NOT NULL`, `DROP COLUMN `+refusal
	if when != "" {
		add = `ADD CONSTRAINT ` + refusal + ` CHECK (NOT (` + strings.ReplaceAll(when, "NEW.", "") + `))`
		drop = `DROP CONSTRAINT ` + refusal
	}
	run(t, db, `ALTER TABLE `+table+` `+add)
	return func() {
		t.Helper()
		run(t, db, `ALTER TABLE `+table+` `+drop)
	}
}

// AfterInsert 每往 table 里加一行，紧接着在同一个事务里做 do（几句，各以分号结尾，里面用 NEW 取那一行），调 lift 之后不做。
// 靠触发器：没有触发器的（TiDB）跳过这条测试
func AfterInsert(t testing.TB, db *database.DB, table, do string) (lift func()) {
	t.Helper()
	if mysqltest.IsTiDB(t, db.Conn) {
		t.Skip("TiDB 没有触发器")
	}
	run(t, db, `CREATE TRIGGER after_insert AFTER INSERT ON `+table+` FOR EACH ROW BEGIN `+do+` END`)
	return func() {
		t.Helper()
		run(t, db, `DROP TRIGGER after_insert`)
	}
}
