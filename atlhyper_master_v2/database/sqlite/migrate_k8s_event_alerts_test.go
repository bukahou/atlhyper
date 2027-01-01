// atlhyper_master_v2/database/sqlite/migrate_k8s_event_alerts_test.go
// 去掉逐条 K8s 事件的通知：库里剩下的告警、规则里的这一种来源、送达记录的标题代码
package sqlite

import "testing"

func TestMigrate_K8sEventAlertsDropped(t *testing.T) {
	db := openTestDB(t)
	migrateTo(t, db, 125)
	const at = "'2026-12-20T00:00:00Z'"
	for _, s := range []string{
		`INSERT INTO notify_policy (id, k8s_event_alerts_enabled, min_severity, default_receiver_ids, updated_at) VALUES (1, 1, 'high', '[2]', ` + at + `)
			ON CONFLICT(id) DO UPDATE SET k8s_event_alerts_enabled = 1, min_severity = 'high', default_receiver_ids = '[2]'`,
		`INSERT INTO alerts (fingerprint, source, cluster_id, severity, status, kind, starts_at, updated_at) VALUES
			('k8s_event:prod:Pod/shop/api-1:BackOff', 'k8s_event', 'prod', 'low', 'firing', 'firing', ` + at + `, ` + at + `),
			('incident:inc-1', 'incident', 'prod', 'high', 'firing', 'firing', ` + at + `, ` + at + `)`,
		`INSERT INTO notify_rules (id, name, position, sources, created_at, updated_at) VALUES
			(1, '全部', 1, '[]', ` + at + `, ` + at + `),
			(2, '只有逐条事件', 2, '["k8s_event"]', ` + at + `, ` + at + `),
			(3, '几种', 3, '["incident","k8s_event","telemetry"]', ` + at + `, ` + at + `),
			(4, '没写它', 4, '["heartbeat"]', ` + at + `, ` + at + `),
			(5, '只有它，带空格', 5, '[ "k8s_event" ]', ` + at + `, ` + at + `),
			(6, '只有它，写了两遍', 6, '["k8s_event","k8s_event"]', ` + at + `, ` + at + `),
			(7, '几种，带空格又重复', 7, '[ "k8s_event", "incident", "k8s_event" ]', ` + at + `, ` + at + `),
			(8, '存坏了的', 8, '', ` + at + `, ` + at + `)`,
		`INSERT INTO notify_deliveries (batch_id, fingerprint, alert_title, kind, status, title_code, title_params, created_at, updated_at) VALUES
			('b1', 'k8s_event:prod:Pod/shop/api-1:BackOff', 'Pod shop/api-1 BackOff', 'firing', 'sent', 'k8s_event', '{"kind":"Pod"}', ` + at + `, ` + at + `),
			('b2', 'heartbeat:prod', 'prod', 'firing', 'sent', 'agent_offline', '{"cluster":"prod"}', ` + at + `, ` + at + `)`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(db); err != nil {
		t.Fatalf("从第 125 版升级: %v", err)
	}
	if columnNames(t, db, "notify_policy")["k8s_event_alerts_enabled"] {
		t.Error("策略里不再有这个开关")
	}
	for query, want := range map[string]string{
		`SELECT min_severity || default_receiver_ids FROM notify_policy WHERE id = 1`:                                 `high[2]`,
		`SELECT group_concat(fingerprint) FROM alerts`:                                                                `incident:inc-1`,
		`SELECT group_concat(id || sources, ' ') FROM (SELECT id, sources FROM notify_rules ORDER BY id)`:             `1[] 3["incident","telemetry"] 4["heartbeat"] 7["incident"] 8`,
		`SELECT title_code || '|' || title_params || '|' || alert_title FROM notify_deliveries WHERE batch_id = 'b1'`: `|{}|Pod shop/api-1 BackOff`,
		`SELECT title_code || title_params FROM notify_deliveries WHERE batch_id = 'b2'`:                              `agent_offline{"cluster":"prod"}`,
	} {
		if got := scalar(t, db, query); got != want {
			t.Errorf("%s\n得到 %q，应为 %q", query, got, want)
		}
	}
}
