package sqlite

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// 第 74 版加处理人版本表：第 73 版的已有库里有处理人、没有版本的事件读出来版本为 0（照旧），带着 0 能推进一次；
// 空库与升级后的已有库同样能按条件推进、版本对不上时不推进
func TestMigrate_IncidentOwnerVersions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 73); err != nil {
		t.Fatalf("迁到第 73 版: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, started_at, created_at) VALUES ('inc-old', 'c1', 'incident', 'high', 'shop/deployment/checkout', '2026-12-01T05:00:00Z', '2026-12-01T05:00:00Z')`,
		`INSERT INTO incident_owners (incident_id, user_id, name, claimed_at, awaiting) VALUES ('inc-old', 7, 'bob', '2026-12-01T05:01:00Z', 0)`,
	} {
		if _, err := existing.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 73 版升级: %v", err)
	}
	if got, want := schemaVersion(t, existing), latestVersion(t); got != want {
		t.Errorf("版本 = %d, want %d", got, want)
	}
	d := &incidentOwnerDialect{}
	versionOf := func(conn *sql.DB, id string) int64 {
		t.Helper()
		q, args := d.SelectVersions([]string{id})
		rows, err := conn.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var v int64
		for rows.Next() {
			var got string
			if err := rows.Scan(&got, &v); err != nil {
				t.Fatal(err)
			}
		}
		return v
	}
	if v := versionOf(existing, "inc-old"); v != 0 {
		t.Errorf("改版前的事件读出来版本为 0：%d", v)
	}
	q, args := d.Select("inc-old")
	if old, err := d.ScanRow(existing.QueryRow(q, args...)); err != nil || old.UserID != 7 || old.Awaiting {
		t.Errorf("处理人那一行照旧：%+v %v", old, err)
	}

	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if _, err := fresh.Exec(`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, started_at, created_at) VALUES ('inc-old', 'c1', 'incident', 'high', 'shop/deployment/checkout', '2026-12-01T05:00:00Z', '2026-12-01T05:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	for label, conn := range map[string]*sql.DB{"第 73 版的已有库": existing, "空库": fresh} {
		advance := func(expected int64) int64 {
			t.Helper()
			q, args := d.AdvanceVersion("inc-old", expected)
			res, err := conn.Exec(q, args...)
			if err != nil {
				t.Fatalf("%s：推进版本: %v", label, err)
			}
			n, _ := res.RowsAffected()
			return n
		}
		if n := advance(1); n != 0 {
			t.Errorf("%s：版本对不上（库里是 0）不推进：%d 行", label, n)
		}
		if n := advance(0); n != 1 || versionOf(conn, "inc-old") != 1 {
			t.Errorf("%s：带 0 推进到 1：%d 行，版本 %d", label, n, versionOf(conn, "inc-old"))
		}
		if n := advance(0); n != 0 {
			t.Errorf("%s：已是 1 时带 0 不推进：%d 行", label, n)
		}
		if n := advance(1); n != 1 || versionOf(conn, "inc-old") != 2 {
			t.Errorf("%s：带 1 推进到 2：%d 行，版本 %d", label, n, versionOf(conn, "inc-old"))
		}
		if _, err := conn.Exec(`UPDATE aiops_incidents SET state = 'stable' WHERE id = 'inc-old'`); err != nil {
			t.Fatal(err)
		}
		if n := advance(2); n != 0 {
			t.Errorf("%s：事件已不在进行中不推进：%d 行", label, n)
		}
	}
}
