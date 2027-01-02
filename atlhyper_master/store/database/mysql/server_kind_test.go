package mysql

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database/mysql/mysqltest"
	"AtlHyper/common/logger/loggertest"
)

func TestServerFrom(t *testing.T) {
	for name, tc := range map[string]struct {
		settings map[string]string
		want     server
	}{
		"MySQL 没有这两个变量": {nil, server{}},
		"TiDB 打开了约束":    {map[string]string{"tidb_txn_mode": "pessimistic", "tidb_enable_check_constraint": "ON"}, server{tidb: true}},
		"TiDB 默认不管约束":   {map[string]string{"tidb_txn_mode": "pessimistic", "tidb_enable_check_constraint": "OFF"}, server{tidb: true, ignoresChecks: true}},
		"老版本没有约束的开关":    {map[string]string{"tidb_txn_mode": ""}, server{tidb: true, ignoresChecks: true}},
	} {
		if got := serverFrom(tc.settings); got != tc.want {
			t.Errorf("%s：%+v，应是 %+v", name, got, tc.want)
		}
	}
}

// 约束不起作用时提醒一句，写明少了哪一层、怎么打开、什么时候打开；别的不说
func TestServer_WarnsAboutChecks(t *testing.T) {
	exported, _ := loggertest.CaptureExport(t)
	server{}.warn("atlhyper")
	server{tidb: true}.warn("atlhyper")
	if got := exported.Records(); len(got) != 0 {
		t.Fatalf("没有少什么却说了：%+v", got)
	}
	server{tidb: true, ignoresChecks: true}.warn("atlhyper")
	got := exported.Records()
	if len(got) != 1 {
		t.Fatalf("应当恰好提醒一句：%+v", got)
	}
	for _, part := range []string{"约束不起作用", "第一次启动（建表）之前", "SET GLOBAL tidb_enable_check_constraint = ON"} {
		if !strings.Contains(got[0].Message, part) {
			t.Errorf("没有写「%s」：%s", part, got[0].Message)
		}
	}
}

// 事务里等到锁之后要读得到别人刚写完的：TiDB 改成每一句各看最新的，MySQL 照它的默认
func TestOpen_IsolationForThisServer(t *testing.T) {
	_, db := openEmpty(t)
	want := "REPEATABLE-READ"
	if mysqltest.IsTiDB(t, db.DB) {
		want = "READ-COMMITTED"
		if got := db.text(`SELECT @@session.tidb_txn_mode`); got != "pessimistic" {
			t.Errorf("事务是 %q，应是悲观的", got)
		}
	}
	if got := db.text(`SELECT @@session.transaction_isolation`); got != want {
		t.Errorf("隔离级别是 %q，应是 %q", got, want)
	}
}
