package sqlite

import (
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/command"
)

// 第 89 版：指令历史留得下相反的另一份回执，方案能标待核实。第 88 版已有的行升级后两样都是空的，读得出来；
// 两种库上：另一份只留第一次的，待核实的原因标过就不改
func TestMigrate_LateReceipts(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 88)
	seed := func(conn *sql.DB) {
		t.Helper()
		if _, err := conn.Exec(`INSERT INTO command_history (command_id, cluster_id, source, user_id, issuer, action, params, status, created_at)
			VALUES ('cmd-1', 'c1', 'web', 1, 'user:1', 'restart', '{}', 'success', '2026-12-01T00:00:00Z')`); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at)
			VALUES ('plan-1', 'c1', 'manual', 't', '{}', 600, 1, 'succeeded', 'shop/deployment/checkout', '2026-12-01T00:00:00Z', '2026-12-01T00:01:00Z')`); err != nil {
			t.Fatal(err)
		}
	}
	seed(existing)
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 88 版升级: %v", err)
	}
	fresh := openLatestTestDB(t)
	seed(fresh)
	commands, plans := NewDialect().Command(), &actionPlanDialect{}
	read := func(conn *sql.DB) (*database.CommandHistory, *database.ActionPlan) {
		t.Helper()
		q, args := commands.SelectByCommandID("cmd-1")
		rows, err := conn.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		if !rows.Next() {
			t.Fatal("指令历史读不到")
		}
		cmd, err := commands.ScanRow(rows)
		if err != nil {
			t.Fatal(err)
		}
		q, args = plans.SelectByID("plan-1")
		plan, err := plans.ScanPlan(conn.QueryRow(q, args...))
		if err != nil {
			t.Fatal(err)
		}
		return cmd, plan
	}
	for label, conn := range map[string]*sql.DB{"第 88 版的已有库": existing, "空库": fresh} {
		if cmd, plan := read(conn); cmd.Status != command.StatusSuccess || cmd.ConflictResult != "" || cmd.ConflictAt != nil || plan.NeedsVerification != "" {
			t.Errorf("%s：没有的为空：%+v %q", label, cmd, plan.NeedsVerification)
		}
		for _, v := range []string{"first", "second"} {
			q, args := commands.KeepConflict("cmd-1", v, time.Now())
			if _, err := conn.Exec(q, args...); err != nil {
				t.Fatal(err)
			}
			q, args = plans.MarkNeedsVerification("plan-1", v)
			if _, err := conn.Exec(q, args...); err != nil {
				t.Fatal(err)
			}
		}
		if cmd, plan := read(conn); cmd.ConflictResult != "first" || cmd.ConflictAt == nil || plan.NeedsVerification != "first" {
			t.Errorf("%s：只留第一次的：%q %v %q", label, cmd.ConflictResult, cmd.ConflictAt, plan.NeedsVerification)
		}
	}
}
