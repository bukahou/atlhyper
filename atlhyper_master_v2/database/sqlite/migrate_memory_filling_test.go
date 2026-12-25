package sqlite

import (
	"testing"
	"time"
)

// 第 99 版：事件证据多「内存快到上限」那一栏，各集群的内存走势各一行。在第 98 版的已有库上升级（已有的证据不动），空库直接建；
// 走势再写一次是覆盖，不会越写越多
func TestMigrate_MemoryFilling_ExistingV98Database(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 98)
	for _, q := range []string{
		`INSERT INTO aiops_incidents (id, cluster_id, state, severity, root_cause, peak_risk, started_at, created_at, subject)
			VALUES ('inc-1', 'c1', 'incident', 'medium', 'shop/deployment/checkout', 0.6, '2026-01-05T03:00:00Z', '2026-01-05T03:00:00Z', 'shop/deployment/checkout')`,
		`INSERT INTO aiops_incident_signals (incident_id, entity_key, metric, first_seen, last_seen, hits, max_score, detail)
			VALUES ('inc-1', 'shop/pod/checkout-1', 'container_anomaly', '2026-01-05T03:00:00Z', '2026-01-05T03:05:00Z', 3, 0.6, '容器异常')`,
	} {
		if _, err := existing.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, existing, `SELECT hits || '/' || detail || '/' || memory FROM aiops_incident_signals`); got != "3/容器异常/" {
		t.Errorf("已有的证据不动、新的一栏为空：%q", got)
	}
	empty := openLatestTestDB(t)
	query, args := memoryTrendDialect{}.Upsert("c1", []byte("第二份"), time.Date(2026, 1, 6, 3, 0, 0, 0, time.UTC))
	for label, exec := range map[string]func() error{
		"升级来的库": func() error { _, err := existing.Exec(query, args...); return err },
		"空库":    func() error { _, err := empty.Exec(query, args...); return err },
	} {
		if err := exec(); err != nil {
			t.Errorf("%s：%v", label, err)
		}
		if err := exec(); err != nil {
			t.Errorf("%s再写一次：%v", label, err)
		}
	}
	if got := scalar(t, empty, `SELECT COUNT(*) || '/' || MAX(CAST(trends AS TEXT)) FROM aiops_memory_trends`); got != "1/第二份" {
		t.Errorf("一个集群一行：%q", got)
	}
}
