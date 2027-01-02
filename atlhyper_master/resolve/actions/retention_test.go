package actions

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 不挂在事件上的方案（容量页、手动建的）按自己结束的时刻过保留期就删，连同步骤；
// 还没结束的（待批准、执行、观察、改回去中）不删；挂在事件上的随事件删，这里不动
func TestPlan_PurgeDetachedBefore(t *testing.T) {
	db := dbForTest(t)
	svc := NewPlanService(db.ActionPlans, &fakeCmds{}, &fakeSnaps{}, &fakeIncidents{}, &fakePolicy{}, &fakeAudit{})
	t.Cleanup(svc.Stop)
	now := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	old, recent := database.Stamp(now.Add(-200*24*time.Hour)), database.Stamp(now.Add(-time.Hour))
	for _, p := range []struct{ id, incident, status, updated string }{
		{"cap-old-done", "", model.PlanSucceeded, old},
		{"manual-old-kept", "", model.PlanKept, old},
		{"cap-recent-done", "", model.PlanRolledBack, recent},
		{"cap-old-proposed", "", model.PlanProposed, old},
		{"cap-old-watching", "", model.PlanWatching, old},
		{"inc-old-done", "inc-1", model.PlanFailed, old},
	} {
		if _, err := db.Conn.Exec(`INSERT INTO action_plans (id, cluster_id, incident_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at,
				rationale, before_json, approved_by, criteria_note, reason_json, approval_gaps, after_rollback, evidence_json, needs_verification)
			VALUES (?, 'c1', ?, 'capacity', 't', '{}', 600, 1, ?, ?, ?, ?, '', '', '', '', '', '', '', '', '')`, p.id, p.incident, p.status, "data/deployment/"+p.id, old, p.updated); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Conn.Exec(`INSERT INTO action_plan_steps (plan_id, seq, at, status, actor, code, confirmed_by, unmet, detail) VALUES (?, 1, ?, 'proposed', 'alice', '', '', '', '')`, p.id, old); err != nil {
			t.Fatal(err)
		}
	}

	n, err := svc.PurgeDetachedBefore(context.Background(), now.Add(-180*24*time.Hour))
	if err != nil || n != 2 {
		t.Fatalf("删了 %d 个，err %v；应删 2 个", n, err)
	}
	for id, want := range map[string]bool{"cap-old-done": false, "manual-old-kept": false, "cap-recent-done": true,
		"cap-old-proposed": true, "cap-old-watching": true, "inc-old-done": true} {
		p, err := db.ActionPlans.Get(context.Background(), id)
		if err != nil || (p != nil) != want {
			t.Errorf("%s 还在 = %v，应为 %v（%v）", id, p != nil, want, err)
		}
		steps, _ := db.ActionPlans.Steps(context.Background(), id)
		if (len(steps) > 0) != want {
			t.Errorf("%s 的步骤还在 = %v，应为 %v", id, len(steps) > 0, want)
		}
	}
}
