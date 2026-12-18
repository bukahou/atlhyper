package sqlite

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// 第 77 版：方案记下改的是哪一个对象（target_uid、target_created_at）。第 76 版已有的方案升级后两项为空（读出来为没记），
// 新旧库都能写、批准时能重记、能读回
func TestMigrate_PlanTargetIdentity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 76); err != nil {
		t.Fatalf("迁到第 76 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at, approved_by, approved_at)
		VALUES ('plan-old', 'c1', 'investigation', 't', '{}', 600, 1, 'watching', 'shop/deployment/checkout', '2026-12-01T00:00:00Z', '2026-12-01T00:01:00Z', 'alice', '2026-12-01T00:01:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 76 版升级: %v", err)
	}
	plans := &actionPlanDialect{}
	q, args := plans.SelectByID("plan-old")
	old, err := plans.ScanPlan(existing.QueryRow(q, args...))
	if err != nil || old.TargetUID != "" || !old.TargetCreatedAt.IsZero() || old.Status != "watching" {
		t.Fatalf("旧方案读出来没记对象：%+v %v", old, err)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	created := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for label, conn := range map[string]*sql.DB{"第 76 版的已有库": existing, "空库": fresh} {
		row := *old
		row.ID, row.TargetKey, row.Status, row.TargetUID, row.TargetCreatedAt = "plan-new", "shop/deployment/gateway", "proposed", "", created
		q, args := plans.Insert(&row)
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：建方案: %v", label, err)
		}
		row.Status, row.TargetUID = "executing", "00000000-0000-0000-0000-000000000001"
		q, args = plans.UpdateFrom(&row, "proposed")
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：批准时重记: %v", label, err)
		}
		q, args = plans.SelectByID("plan-new")
		got, err := plans.ScanPlan(conn.QueryRow(q, args...))
		if err != nil || got.TargetUID != row.TargetUID || !got.TargetCreatedAt.Equal(created) {
			t.Errorf("%s：读回：%+v %v", label, got, err)
		}
	}
}
