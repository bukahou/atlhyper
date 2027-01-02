package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func TestAuditDeleteBefore(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, at := range []time.Time{now.Add(-200 * 24 * time.Hour), now.Add(-time.Hour)} {
		if err := db.Audit.Create(ctx, &database.AuditLog{Timestamp: at, Action: "login", Resource: "user", Method: "POST", Path: "/x", StatusCode: 200}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := db.Audit.DeleteBefore(ctx, now.Add(-180*24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("DeleteBefore = (%d, %v), want (1, nil)", n, err)
	}
	if left, _ := db.Audit.Count(ctx, database.AuditQueryOpts{}); left != 1 {
		t.Errorf("剩 %d 条，want 1", left)
	}
}

// 只删「已恢复且恢复得够早」的事件，子表（成员实体）随外键级联删除
func TestIncidentDeleteResolvedBefore(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	old := now.Add(-200 * 24 * time.Hour)

	storeIncident(t, db, "old-resolved", "c1", "default/pod/a", old)
	storeIncident(t, db, "recent-resolved", "c1", "default/pod/b", now.Add(-time.Hour))
	storeIncident(t, db, "old-open", "c1", "default/pod/c", old)
	if err := db.AIOpsIncident.Resolve(ctx, "old-resolved", old.Add(time.Hour), "recovered"); err != nil {
		t.Fatal(err)
	}
	if err := db.AIOpsIncident.Resolve(ctx, "recent-resolved", now.Add(-30*time.Minute), "recovered"); err != nil {
		t.Fatal(err)
	}

	n, err := db.AIOpsIncident.DeleteResolvedBefore(ctx, now.Add(-180*24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("DeleteResolvedBefore = (%d, %v), want (1, nil)", n, err)
	}
	for id, wantExists := range map[string]bool{"old-resolved": false, "recent-resolved": true, "old-open": true} {
		inc, err := db.AIOpsIncident.GetByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if (inc != nil) != wantExists {
			t.Errorf("%s 存在 = %v, want %v", id, inc != nil, wantExists)
		}
	}
	var children int
	if err := db.Conn.QueryRow("SELECT COUNT(*) FROM aiops_incident_entities WHERE incident_id = 'old-resolved'").Scan(&children); err != nil {
		t.Fatal(err)
	}
	if children != 0 {
		t.Errorf("被删事件的成员实体应级联删除，剩 %d 行", children)
	}
}

// 删事件时，没有外键的子表（处理人与处理人版本、复盘、方案与步骤）一起删；别的事件的、不属于事件的方案不动
func TestIncidentDeleteResolvedBefore_Children(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	old := now.Add(-200 * 24 * time.Hour)
	storeIncident(t, db, "gone", "c1", "default/pod/a", old)
	storeIncident(t, db, "kept", "c1", "default/pod/b", old)
	if err := db.AIOpsIncident.Resolve(ctx, "gone", old.Add(time.Hour), "recovered"); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Conn.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	stamp := database.Stamp(old)
	for _, id := range []string{"gone", "kept"} {
		exec(`INSERT INTO incident_owners (incident_id, user_id, name, claimed_at) VALUES (?, 1, 'x', ?)`, id, stamp)
		exec(`INSERT INTO incident_postmortems (incident_id, cluster_id, status, updated_at, times_json, draft_model, draft_error, confirmed_by, skip_reason) VALUES (?, 'c1', 'draft', ?, '', '', '', '', '')`, id, stamp)
		exec(`INSERT INTO incident_owner_versions (incident_id, version) VALUES (?, 3)`, id)
	}
	for id, inc := range map[string]string{"p-gone": "gone", "p-kept": "kept", "p-capacity": ""} {
		exec(`INSERT INTO action_plans (id, cluster_id, incident_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at,
				rationale, before_json, approved_by, criteria_note, reason_json, approval_gaps, after_rollback, evidence_json, needs_verification)
			VALUES (?, 'c1', ?, 'investigation', 't', '{}', 600, 1, 'succeeded', ?, ?, ?, '', '', '', '', '', '', '', '', '')`, id, inc, "data/deployment/"+id, stamp, stamp)
		exec(`INSERT INTO action_plan_steps (plan_id, seq, at, status, actor, command_id, code, confirmed_by, unmet, detail) VALUES (?, 1, ?, 'executing', '', '', '', '', '', '')`, id, stamp)
	}

	if n, err := db.AIOpsIncident.DeleteResolvedBefore(ctx, now.Add(-180*24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("DeleteResolvedBefore = (%d, %v)", n, err)
	}
	count := func(q string) int {
		var n int
		if err := db.Conn.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for q, want := range map[string]int{
		"SELECT COUNT(*) FROM incident_owners":                                    1,
		"SELECT COUNT(*) FROM incident_owner_versions WHERE incident_id = 'gone'": 0,
		"SELECT COUNT(*) FROM incident_owner_versions WHERE incident_id = 'kept'": 1,
		"SELECT COUNT(*) FROM incident_postmortems":                               1,
		"SELECT COUNT(*) FROM action_plans":                                       2, // 留下 kept 的与不属于事件的
		"SELECT COUNT(*) FROM action_plan_steps":                                  2,
		"SELECT COUNT(*) FROM incident_owners WHERE incident_id = 'gone'":         0,
		"SELECT COUNT(*) FROM action_plans WHERE id = 'p-capacity'":               1,
		"SELECT COUNT(*) FROM action_plan_steps WHERE plan_id = 'p-gone'":         0,
		"SELECT COUNT(*) FROM incident_postmortems WHERE incident_id = 'gone'":    0,
	} {
		if got := count(q); got != want {
			t.Errorf("%s = %d, want %d", q, got, want)
		}
	}
}
