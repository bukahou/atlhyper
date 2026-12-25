package sqlite

import "testing"

// 第 98 版：人认作新的平时的几项。在第 97 版的已有库上升级（已有的事件不动），空库直接建；建好就能写，认下之后才能撤
func TestMigrate_NewUsuals_ExistingV97Database(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 97)
	if _, err := existing.Exec(`INSERT INTO aiops_incidents (id, cluster_id, state, severity, root_cause, peak_risk, started_at, created_at, subject)
		VALUES ('inc-1', 'c1', 'incident', 'medium', 'shop/service/checkout', 0.6, '2026-01-05T03:00:00Z', '2026-01-05T03:00:00Z', 'shop/service/checkout')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := scalar(t, existing, `SELECT state FROM aiops_incidents WHERE id = 'inc-1'`); got != "incident" {
		t.Errorf("已有的事件不动：%q", got)
	}
	empty := openLatestTestDB(t)
	if _, err := existing.Exec(insertNewUsual); err != nil {
		t.Errorf("升级来的库：%v", err)
	}
	if _, err := empty.Exec(insertNewUsual); err != nil {
		t.Errorf("空库：%v", err)
	}
	if got := scalar(t, empty, `SELECT end_reason || '/' || accepted_ms_p99 FROM new_usuals`); got != "/0.0" {
		t.Errorf("默认还算数：%q", got)
	}
}

const insertNewUsual = `INSERT INTO new_usuals (cluster_id, service_key, entity_key, metric, incident_id, numbers, accepted_by, accepted_at)
	VALUES ('c1', 'shop/checkout', 'shop/service/checkout', 'sustained_latency', 'inc-1', '{}', 'alice', '2026-01-06T03:00:00Z')`
