package sqlite

import (
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 第 95 版：事件的信号带上「比平时差」的几个数（usual）。第 94 版已有的信号升级后为空串、其余不变；新旧库都能写能读，再写一次取最近的
func TestMigrate_SignalUsual(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 94)
	if _, err := existing.Exec(`INSERT INTO aiops_incident_signals (incident_id, entity_key, metric, first_seen, last_seen, hits, max_score, detail, reason, model_detail)
		VALUES ('inc-old', 'shop/service/checkout', 'apm_p99_latency', '2026-12-01T00:00:00Z', '2026-12-01T00:05:00Z', 3, 0.6, 'P99', '', '')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 94 版升级: %v", err)
	}
	d := &aIOpsIncidentDialect{}
	read := func(conn *sql.DB, id string) *database.AIOpsIncidentSignal {
		t.Helper()
		q, args := d.SelectSignals(id)
		rows, err := conn.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		if !rows.Next() {
			t.Fatalf("%s 读不出", id)
		}
		got, err := d.ScanSignal(rows)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(existing, "inc-old"); got.UsualJSON != "" || got.Hits != 3 || got.Detail != "P99" {
		t.Errorf("已有的信号：%+v", got)
	}
	for label, conn := range map[string]*sql.DB{"第 94 版的已有库": existing, "空库": openLatestTestDB(t)} {
		for _, usual := range []string{`{"unit":"ms","now":480}`, `{"unit":"ms","now":510}`} {
			q, args := d.UpsertSignal(&database.AIOpsIncidentSignal{IncidentID: "inc-new", EntityKey: "shop/service/checkout", Metric: "sustained_latency", LastSeen: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
				MaxScore: 0.6, UsualJSON: usual})
			if _, err := conn.Exec(q, args...); err != nil {
				t.Fatalf("%s：写: %v", label, err)
			}
			if got := read(conn, "inc-new"); got.UsualJSON != usual {
				t.Errorf("%s：读回 %q，应是 %q", label, got.UsualJSON, usual)
			}
		}
	}
}
