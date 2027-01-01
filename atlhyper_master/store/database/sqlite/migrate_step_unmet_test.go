package sqlite

import (
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 第 84 版：方案下结论的那一步记没达标的条件（unmet）。第 83 版已有的步升级后为空串（没记），新旧库都能写能读
func TestMigrate_PlanStepUnmet(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 83)
	if _, err := existing.Exec(`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at)
		VALUES ('plan-old', 'c1', 'investigation', 't', '{}', 600, 1, 'rolled_back', 'shop/deployment/checkout', '2026-12-01T00:00:00Z', '2026-12-01T00:11:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := existing.Exec(`INSERT INTO action_plan_steps (plan_id, seq, at, status, actor, command_id, code, confirmed_by)
		VALUES ('plan-old', 1, '2026-12-01T00:11:00Z', 'rolling_back', 'atlhyper', 'cmd-1', 'criteria_not_met', 'receipt')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 83 版升级: %v", err)
	}
	d := &actionPlanDialect{}
	last := func(conn *sql.DB) database.ActionPlanStep {
		t.Helper()
		q, args := d.SelectSteps("plan-old")
		rows, err := conn.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var s database.ActionPlanStep
		for rows.Next() {
			if s, err = d.ScanStep(rows); err != nil {
				t.Fatal(err)
			}
		}
		return s
	}
	if old := last(existing); old.UnmetJSON != "" || old.ConfirmedBy != "receipt" || old.Code != "criteria_not_met" {
		t.Fatalf("旧的步没记没达标的条件、别的照旧：%+v", old)
	}
	for label, conn := range map[string]*sql.DB{"第 83 版的已有库": existing, "空库": openLatestTestDB(t)} {
		q, args := d.InsertStep(database.ActionPlanStep{PlanID: "plan-old", At: time.Date(2026, 12, 1, 0, 12, 0, 0, time.UTC), Status: "failed", Actor: "atlhyper",
			Code: "too_few_requests", UnmetJSON: `[{"metric":"service.p99_ms"}]`})
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：写一步: %v", label, err)
		}
		if got := last(conn); got.UnmetJSON != `[{"metric":"service.p99_ms"}]` {
			t.Errorf("%s：读回：%+v", label, got)
		}
	}
}
