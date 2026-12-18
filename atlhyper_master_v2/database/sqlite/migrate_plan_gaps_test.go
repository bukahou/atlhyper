package sqlite

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// 第 72 版：方案记批准那一刻缺的几项（approval_gaps）、审计记批准方案时缺的几项（plan_gaps）。
// 第 71 版已有的方案与审计升级后都是空串（读出来为没记），新旧库都能写能读
func TestMigrate_PlanApprovalGaps(t *testing.T) {
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 71); err != nil {
		t.Fatalf("迁到第 71 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at, approved_by, approved_at)
		VALUES ('plan-old', 'c1', 'investigation', 't', '{}', 600, 1, 'watching', 'data/deployment/db', '2026-12-01T00:00:00Z', '2026-12-01T00:01:00Z', 'alice', '2026-12-01T00:01:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := existing.Exec(`INSERT INTO audit_logs (timestamp, user_id, username, role, source, action, resource, method, path, request_body, status_code, success,
		error_message, ip, user_agent, duration_ms)
		VALUES ('2026-12-01T00:01:00Z', 1, 'alice', 3, 'web', 'approve', 'action_plan', 'POST', '/api/v2/plans/plan-old/approve', '', 200, 1, '', '', '', 0)`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 71 版升级: %v", err)
	}
	plans, audits := &actionPlanDialect{}, &auditDialect{}
	q, args := plans.SelectByID("plan-old")
	old, err := plans.ScanPlan(existing.QueryRow(q, args...))
	if err != nil || old.ApprovalGapsJSON != "" || old.ApprovedBy != "alice" {
		t.Fatalf("旧方案读出来没记批准时的缺项：%+v %v", old, err)
	}
	q, args = audits.List(database.AuditQueryOpts{Limit: 10})
	rows, err := existing.Query(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("旧审计读不出")
	}
	oldAudit, err := audits.ScanRow(rows)
	rows.Close()
	if err != nil || oldAudit.PlanGapsJSON != "" {
		t.Fatalf("旧审计没记缺项：%+v %v", oldAudit, err)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for label, conn := range map[string]*sql.DB{"第 71 版的已有库": existing, "空库": fresh} {
		row := *old
		row.ID, row.TargetKey, row.Status, row.ApprovalGapsJSON = "plan-new", "data/deployment/web", "proposed", ""
		q, args := plans.Insert(&row)
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：建方案: %v", label, err)
		}
		row.Status, row.ApprovalGapsJSON = "executing", `[{"need":"fresh_data","unverified":false}]`
		q, args = plans.UpdateFrom(&row, "proposed")
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：批准时写缺项: %v", label, err)
		}
		q, args = plans.SelectByID("plan-new")
		got, err := plans.ScanPlan(conn.QueryRow(q, args...))
		if err != nil || got.ApprovalGapsJSON != row.ApprovalGapsJSON {
			t.Errorf("%s：缺项读回：%+v %v", label, got, err)
		}
		q, args = audits.Insert(&database.AuditLog{Username: "bob", Action: "approve", Resource: "action_plan", PlanGapsJSON: "[]"})
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：写审计: %v", label, err)
		}
	}
}
