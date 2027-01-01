package sqlite

import (
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 第 91 版：方案带得下依据。第 90 版已有的方案升级后为空串（没对过，与「一条都没有」分开）；两种库上写进去读得回
func TestMigrate_ActionPlanEvidence(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 90)
	const old = `INSERT INTO action_plans (id, cluster_id, source, title, change_json, criteria_json, watch_seconds, reversible, status, target_key, created_at, updated_at)
		VALUES ('plan-1', 'c1', 'investigation', 't', '{}', '[]', 600, 1, 'proposed', 'shop/deployment/checkout', '2026-12-01T00:00:00Z', '2026-12-01T00:01:00Z')`
	if _, err := existing.Exec(old); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 90 版升级: %v", err)
	}
	fresh := openLatestTestDB(t)
	if _, err := fresh.Exec(old); err != nil {
		t.Fatal(err)
	}
	d := &actionPlanDialect{}
	for label, conn := range map[string]*sql.DB{"第 90 版的已有库": existing, "空库": fresh} {
		now := time.Now()
		q, args := d.Insert(&database.ActionPlan{ID: "plan-2", ClusterID: "c1", Source: "investigation", ChangeJSON: "{}", CriteriaJSON: "[]", Status: "proposed", TargetKey: "shop/deployment/checkout", CreatedAt: now, UpdatedAt: now, EvidenceJSON: "[]"})
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
		for id, want := range map[string]string{"plan-1": "", "plan-2": "[]"} {
			q, args := d.SelectByID(id)
			p, err := d.ScanPlan(conn.QueryRow(q, args...))
			if err != nil || p.EvidenceJSON != want {
				t.Errorf("%s %s：%+v %v，期望 %q", label, id, p, err, want)
			}
		}
	}
}
