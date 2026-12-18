package sqlite

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// 第 75 版加服务恢复时刻表：第 74 版的已有库里的事件没有这一行（页面照旧按快照取）；空库与升级后的已有库
// 都能记下、覆盖、删掉；事件删掉时这一行跟着删
func TestMigrate_IncidentRecoveries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const incidentRow = `INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, started_at, created_at) VALUES ('inc-old', 'c1', 'recovery', 'high', 'shop/deployment/checkout', '2026-12-01T05:00:00Z', '2026-12-01T05:00:00Z')`
	existing := openTestDB(t)
	existing.SetMaxOpenConns(1) // PRAGMA 只对当前连接生效
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 74); err != nil {
		t.Fatalf("迁到第 74 版: %v", err)
	}
	if _, err := existing.Exec(incidentRow); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 74 版升级: %v", err)
	}
	if got, want := schemaVersion(t, existing), latestVersion(t); got != want {
		t.Errorf("版本 = %d, want %d", got, want)
	}
	fresh := openTestDB(t)
	fresh.SetMaxOpenConns(1)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if _, err := fresh.Exec(incidentRow); err != nil {
		t.Fatal(err)
	}

	d := &aIOpsIncidentDialect{}
	read := func(conn *sql.DB) (string, string, bool) {
		t.Helper()
		q, args := d.SelectRecovery("inc-old")
		var at, basis string
		err := conn.QueryRow(q, args...).Scan(&at, &basis)
		if err == sql.ErrNoRows {
			return "", "", false
		}
		if err != nil {
			t.Fatal(err)
		}
		return at, basis, true
	}
	exec := func(conn *sql.DB, q string, args []any) {
		t.Helper()
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	first := time.Date(2026, 12, 1, 5, 15, 0, 0, time.FixedZone("", 9*3600))
	for label, conn := range map[string]*sql.DB{"第 74 版的已有库": existing, "空库": fresh} {
		if _, _, ok := read(conn); ok {
			t.Errorf("%s：改版前没有这一行", label)
		}
		q, args := d.UpsertRecovery(&database.AIOpsIncidentRecovery{IncidentID: "inc-old", At: first, Basis: "pods_ready"})
		exec(conn, q, args)
		if at, basis, ok := read(conn); !ok || at != "2026-11-30T20:15:00Z" || basis != "pods_ready" {
			t.Errorf("%s：存 UTC：%q %q %v", label, at, basis, ok)
		}
		q, args = d.UpsertRecovery(&database.AIOpsIncidentRecovery{IncidentID: "inc-old", At: first.Add(time.Minute), Basis: "pod_ready"})
		exec(conn, q, args)
		if at, basis, _ := read(conn); at != "2026-11-30T20:16:00Z" || basis != "pod_ready" {
			t.Errorf("%s：再记一次覆盖：%q %q", label, at, basis)
		}
		q, args = d.DeleteRecovery("inc-old")
		exec(conn, q, args)
		exec(conn, q, args) // 没有时删也不报错
		if _, _, ok := read(conn); ok {
			t.Errorf("%s：删掉后没有", label)
		}
		q, args = d.UpsertRecovery(&database.AIOpsIncidentRecovery{IncidentID: "inc-old", At: first, Basis: "pods_ready"})
		exec(conn, q, args)
		exec(conn, `PRAGMA foreign_keys = ON`, nil)
		exec(conn, `DELETE FROM aiops_incidents WHERE id = 'inc-old'`, nil)
		if _, _, ok := read(conn); ok {
			t.Errorf("%s：事件删掉时跟着删", label)
		}
	}
}
