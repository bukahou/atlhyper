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

// 第 76 版：方案下结论的那一步记改动生效靠什么确认的（confirmed_by）。
// 第 75 版已有的步升级后为空串（没记），新旧库都能写能读
func TestMigrate_PlanStepConfirmedBy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 75); err != nil {
		t.Fatalf("迁到第 75 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at, approved_by, approved_at)
		VALUES ('plan-old', 'c1', 'investigation', 't', '{}', 600, 1, 'succeeded', 'data/deployment/db', '2026-12-01T00:00:00Z', '2026-12-01T00:11:00Z', 'alice', '2026-12-01T00:01:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := existing.Exec(`INSERT INTO action_plan_steps (plan_id, seq, at, status, actor, command_id, code)
		VALUES ('plan-old', 1, '2026-12-01T00:11:00Z', 'succeeded', 'atlhyper', '', 'criteria_met')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 75 版升级: %v", err)
	}
	d := &actionPlanDialect{}
	steps := func(conn *sql.DB, id string) []database.ActionPlanStep {
		q, args := d.SelectSteps(id)
		rows, err := conn.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []database.ActionPlanStep
		for rows.Next() {
			s, err := d.ScanStep(rows)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	if old := steps(existing, "plan-old"); len(old) != 1 || old[0].ConfirmedBy != "" || old[0].Code != "criteria_met" {
		t.Fatalf("旧的步读出来没记确认方式：%+v", old)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for label, conn := range map[string]*sql.DB{"第 75 版的已有库": existing, "空库": fresh} {
		if _, err := conn.Exec(`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at)
			VALUES ('plan-new', 'c1', 'investigation', 't', '{}', 600, 1, 'succeeded', 'data/deployment/web', '2026-12-01T00:00:00Z', '2026-12-01T00:11:00Z')`); err != nil {
			t.Fatalf("%s：建方案: %v", label, err)
		}
		q, args := d.InsertStep(database.ActionPlanStep{PlanID: "plan-new", At: time.Date(2026, 12, 1, 0, 11, 0, 0, time.UTC), Status: "succeeded", Actor: "atlhyper",
			Code: "criteria_met", ConfirmedBy: "current_value"})
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：写一步: %v", label, err)
		}
		if got := steps(conn, "plan-new"); len(got) != 1 || got[0].ConfirmedBy != "current_value" {
			t.Errorf("%s：确认方式读回：%+v", label, got)
		}
	}
}
