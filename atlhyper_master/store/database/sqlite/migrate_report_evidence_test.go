package sqlite

import (
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 第 86 版：报告记按几点的情况查的（evidence_at）与存下时事件变没变（outdated）。第 85 版的报告升级后两样都空、按报告时刻减去用时算；
// 同一秒的两份按编号排；事件已不是给的样子时不写
func TestMigrate_ReportEvidenceAt(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 85)
	if _, err := existing.Exec(`INSERT INTO ai_reports (incident_id, cluster_id, role, trigger, duration_ms, created_at) VALUES ('inc-1', 'c1', 'analysis', 'manual', 90000, '2026-12-01T00:10:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 85 版升级: %v", err)
	}
	d := &aiReportDialect{}
	list := func(conn *sql.DB) []*database.AIReport {
		t.Helper()
		q, args := d.SelectByIncident("inc-1")
		rows, err := conn.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []*database.AIReport
		for rows.Next() {
			r, err := d.ScanRow(rows)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, r)
		}
		return out
	}
	at := time.Date(2026, 12, 1, 0, 10, 0, 0, time.UTC)
	if old := list(existing); len(old) != 1 || old[0].Outdated != "" || !old[0].EvidenceAt.IsZero() || !old[0].AsOf().Equal(at.Add(-90*time.Second)) {
		t.Fatalf("升级前的报告：%+v", old)
	}
	for label, conn := range map[string]*sql.DB{"第 85 版的已有库": existing, "空库": openLatestTestDB(t)} {
		if _, err := conn.Exec(`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, peak_risk, started_at, duration_s, recurrence, created_at)
			VALUES ('inc-1', 'c1', 'incident', 'high', 'shop/service/checkout', 0, '2026-12-01T00:00:00Z', 0, 1, '2026-12-01T00:00:00Z')`); err != nil {
			t.Fatal(err)
		}
		save := func(summary string, mark database.IncidentMark) int64 {
			t.Helper()
			q, args := d.InsertIfIncident(&database.AIReport{IncidentID: "inc-1", ClusterID: "c1", Role: "analysis", Trigger: "manual", Summary: summary,
				EvidenceAt: at.Add(-time.Minute), Outdated: "recurred", CreatedAt: at}, mark)
			res, err := conn.Exec(q, args...)
			if err != nil {
				t.Fatalf("%s：存报告: %v", label, err)
			}
			n, _ := res.RowsAffected()
			return n
		}
		now := database.IncidentMark{ID: "inc-1", State: "incident", Recurrence: 1}
		if save("first", now) != 1 || save("second", now) != 1 {
			t.Fatalf("%s：事件还是那个样子，要写得进去", label)
		}
		for _, moved := range []database.IncidentMark{{ID: "inc-1", State: "recovery", Recurrence: 1}, {ID: "inc-1", State: "incident", Recurrence: 0}, {ID: "gone", State: "incident", Recurrence: 1}} {
			if save("late", moved) != 0 {
				t.Errorf("%s：事件已不是 %+v，不该写", label, moved)
			}
		}
		got := list(conn)
		if got[0].Summary != "second" || got[1].Summary != "first" || !got[0].NewerThan(got[1]) || got[0].Outdated != "recurred" || !got[0].AsOf().Equal(at.Add(-time.Minute)) {
			t.Errorf("%s：同一秒的后存的在前：%+v %+v", label, got[0], got[1])
		}
		if latest := database.LatestReport([]*database.AIReport{got[1], got[0]}, "analysis", nil); latest.Summary != "second" {
			t.Errorf("%s：不论给的次序，最近的一份都是后存的：%+v", label, latest)
		}
	}
}
