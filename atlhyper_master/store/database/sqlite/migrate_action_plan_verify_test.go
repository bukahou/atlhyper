package sqlite

import (
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 第 90 版：方案步骤带得下附带内容。第 89 版已有的步骤升级后为空串、照常读；两种库上：写进去读得回，待核实只在状态与原因都对得上时清得掉
func TestMigrate_ActionPlanVerify(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 89)
	seed := func(conn *sql.DB) {
		t.Helper()
		for _, q := range []string{
			`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at, needs_verification)
			VALUES ('plan-1', 'c1', 'manual', 't', '{}', 600, 1, 'failed', 'shop/deployment/checkout', '2026-12-01T00:00:00Z', '2026-12-01T00:01:00Z', 'conflicting_receipts')`,
			`INSERT INTO action_plan_steps (plan_id, seq, at, status, actor, command_id, code, confirmed_by) VALUES ('plan-1', 1, '2026-12-01T00:00:00Z', 'proposed', 'alice', '', '', '')`,
		} {
			if _, err := conn.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
	}
	seed(existing)
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 89 版升级: %v", err)
	}
	fresh := openLatestTestDB(t)
	seed(fresh)
	d := &actionPlanDialect{}
	for label, conn := range map[string]*sql.DB{"第 89 版的已有库": existing, "空库": fresh} {
		q, args := d.InsertStep(database.ActionPlanStep{PlanID: "plan-1", At: time.Now(), Status: "failed", Actor: "bob", Code: "verified_effective", DetailJSON: `{"note":"seen"}`})
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
		q, args = d.SelectSteps("plan-1")
		rows, err := conn.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		details := []string{}
		for rows.Next() {
			st, err := d.ScanStep(rows)
			if err != nil {
				t.Fatal(err)
			}
			details = append(details, st.DetailJSON)
		}
		rows.Close()
		if len(details) != 2 || details[0] != "" || details[1] != `{"note":"seen"}` {
			t.Errorf("%s：附带内容：%q", label, details)
		}
		clear := func(status, reason string) int64 {
			t.Helper()
			q, args := d.ClearNeedsVerification(&database.ActionPlan{ID: "plan-1", Status: status, NeedsVerification: reason})
			res, err := conn.Exec(q, args...)
			if err != nil {
				t.Fatal(err)
			}
			n, _ := res.RowsAffected()
			return n
		}
		if clear("watching", "conflicting_receipts") != 0 || clear("failed", "result_unknown") != 0 || clear("failed", "conflicting_receipts") != 1 || clear("failed", "conflicting_receipts") != 0 {
			t.Errorf("%s：状态与原因都对得上才清，只清一次", label)
		}
	}
}
