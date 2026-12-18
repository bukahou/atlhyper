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

// 第 73 版：复盘记 AtlHyper 自己标「不需要」的原因码（skip_reason）。第 72 版已有的复盘（稿、人标的不需要）升级后原因码为空串、
// 状态与正文不变；新旧库都能写能读
func TestMigrate_PostmortemSkipReason(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 72); err != nil {
		t.Fatalf("迁到第 72 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO incident_postmortems (incident_id, cluster_id, status, times_json, sections_json, items_json, draft_model, drafted_at,
		draft_error, updated_at, confirmed_by, confirmed_at) VALUES
		('inc-draft', 'c1', 'draft', '', '{"summary":"s"}', '[]', 'm1', '2026-12-01T00:00:00Z', '', '2026-12-01T00:00:00Z', '', ''),
		('inc-skip', 'c1', 'skipped', '', '{}', '[]', '', '', '', '2026-12-01T00:00:00Z', '', '')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 72 版升级: %v", err)
	}
	d := &postmortemDialect{}
	read := func(conn *sql.DB, id string) *database.IncidentPostmortem {
		t.Helper()
		q, args := d.Select(id)
		rows, err := conn.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		if !rows.Next() {
			t.Fatalf("%s 读不出", id)
		}
		got, err := d.ScanRow(rows)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(existing, "inc-draft"); got.Status != "draft" || got.SkipReason != "" || got.SectionsJSON != `{"summary":"s"}` {
		t.Errorf("已有的稿不变、没有原因码：%+v", got)
	}
	if got := read(existing, "inc-skip"); got.Status != "skipped" || got.SkipReason != "" {
		t.Errorf("已有的「不需要」不变、没有原因码：%+v", got)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for label, conn := range map[string]*sql.DB{"第 72 版的已有库": existing, "空库": fresh} {
		row := &database.IncidentPostmortem{IncidentID: "inc-new", ClusterID: "c1", Status: "skipped", SectionsJSON: "{}", ItemsJSON: "[]",
			UpdatedAt: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), SkipReason: "short_self_recovered"}
		q, args := d.Upsert(row)
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：写: %v", label, err)
		}
		if got := read(conn, "inc-new"); got.SkipReason != "short_self_recovered" {
			t.Errorf("%s：原因码读回：%+v", label, got)
		}
		row.Status, row.SkipReason = "draft", ""
		q, args = d.Upsert(row)
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：改写: %v", label, err)
		}
		if got := read(conn, "inc-new"); got.Status != "draft" || got.SkipReason != "" {
			t.Errorf("%s：改成稿后原因码清掉：%+v", label, got)
		}
	}
}
