package sqlite

import (
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 第 85 版：方案记改回去之后再盯一段的结果（after_rollback）。第 84 版已改回的升级后为空串（不去盯），新旧库都能写、能读、能按它筛
func TestMigrate_PlanAfterRollback(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 84)
	if _, err := existing.Exec(`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, status, target_key, created_at, updated_at)
		VALUES ('plan-old', 'c1', 'investigation', 't', '{}', 600, 1, 'rolled_back', 'shop/deployment/checkout', '2026-12-01T00:00:00Z', '2026-12-01T00:11:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 84 版升级: %v", err)
	}
	d := &actionPlanDialect{}
	list := func(conn *sql.DB, q database.ActionPlanQuery) []*database.ActionPlan {
		t.Helper()
		query, args := d.List(q)
		rows, err := conn.Query(query, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []*database.ActionPlan
		for rows.Next() {
			p, err := d.ScanPlan(rows)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, p)
		}
		return out
	}
	if old := list(existing, database.ActionPlanQuery{}); len(old) != 1 || old[0].AfterRollback != "" || old[0].Status != "rolled_back" {
		t.Fatalf("升级前就已改回的：没盯过：%+v", old)
	}
	at := time.Date(2026, 12, 1, 0, 11, 0, 0, time.UTC)
	for label, conn := range map[string]*sql.DB{"第 84 版的已有库": existing, "空库": openLatestTestDB(t)} {
		row := &database.ActionPlan{ID: "plan-new", ClusterID: "c1", Source: "manual", ChangeJSON: "{}", CriteriaJSON: "[]", Status: "rolling_back", TargetKey: "shop/deployment/web", CreatedAt: at, UpdatedAt: at}
		q, args := d.Insert(row)
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：建方案: %v", label, err)
		}
		row.Status, row.AfterRollback = "rolled_back", "watching"
		q, args = d.UpdateFrom(row, "rolling_back")
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：改状态: %v", label, err)
		}
		got := list(conn, database.ActionPlanQuery{Statuses: []string{"rolled_back"}, AfterRollback: "watching"})
		if len(got) != 1 || got[0].ID != "plan-new" || got[0].AfterRollback != "watching" {
			t.Errorf("%s：只取还在盯的：%+v", label, got)
		}
	}
}
