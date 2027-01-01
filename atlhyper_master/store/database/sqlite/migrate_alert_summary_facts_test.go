package sqlite

import (
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 第 96 版：告警带上那一句的结构化内容（summary_facts）。第 95 版已有的告警升级后为空串、原文不变；新旧库都能写能读
func TestMigrate_AlertSummaryFacts(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 95)
	if _, err := existing.Exec(`INSERT INTO alerts (fingerprint, source, cluster_id, severity, status, kind, title, summary, labels, details, starts_at, updated_at)
		VALUES ('incident:old', 'incident', 'prod', 'high', 'firing', 'firing', '标题', '原文', '{}', '{}', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 95 版升级: %v", err)
	}
	d := &notifyAlertDialect{}
	for label, conn := range map[string]*sql.DB{"第 95 版的已有库": existing, "空库": openLatestTestDB(t)} {
		at := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
		q, args := d.Upsert(&database.NotifyAlert{Fingerprint: "incident:new", Source: "incident", ClusterID: "prod", Severity: "high", Status: "firing", Kind: "firing",
			Summary: "风险已回落", SummaryFacts: `{"code":"risk_cleared"}`, StartsAt: at, UpdatedAt: at})
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s 写入: %v", label, err)
		}
		for fingerprint, want := range map[string]string{"incident:new": `{"code":"risk_cleared"}`, "incident:old": ""} {
			q, args := d.SelectByFingerprint(fingerprint)
			rows, err := conn.Query(q, args...)
			if err != nil {
				t.Fatal(err)
			}
			if rows.Next() {
				if got, err := d.ScanRow(rows); err != nil || got.SummaryFacts != want {
					t.Errorf("%s 的 %s：%+v %v", label, fingerprint, got, err)
				}
			} else if fingerprint == "incident:new" {
				t.Errorf("%s 读不出刚写的", label)
			}
			rows.Close()
		}
	}
}
