package incident

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
)

// 列表：折叠视图里一组只列代表，代表带上组里各起；平铺时各起都在、都带上组（不带组员）
func TestGetIncidents_CoGroupFolded(t *testing.T) {
	s, repo := openSQLiteStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 13, 10, 14, 0, time.UTC)
	for _, id := range []string{"inc-a", "inc-b", "inc-c"} {
		if err := repo.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", State: "incident", Severity: "high",
			Subject: "_cluster/host/" + id + ".example.com", StartedAt: at, CreatedAt: at, Source: database.IncidentSourceDetector, DetectorKey: "probe_unreachable"}); err != nil {
			t.Fatal(err)
		}
	}
	s.ApplyCoGroup(ctx, "inc-a", []string{"inc-a", "inc-b", "inc-c"})

	folded, total, err := s.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: "c1", Grouped: true, Limit: 10})
	if err != nil || total != 1 || len(folded) != 1 {
		t.Fatalf("折叠视图只列代表：%v total=%d %+v", err, total, folded)
	}
	g := folded[0].CoGroup
	if g == nil || !g.Representative || g.Size != 3 || len(g.Members) != 3 || g.Members[0].IncidentID != "inc-a" {
		t.Fatalf("代表带上组里各起：%+v", g)
	}
	flat, _, err := s.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: "c1", Limit: 10})
	if err != nil || len(flat) != 3 {
		t.Fatalf("平铺：%v %d", err, len(flat))
	}
	for _, inc := range flat {
		if inc.CoGroup == nil || inc.CoGroup.ID != "inc-a" || len(inc.CoGroup.Members) != 0 {
			t.Errorf("平铺时每起带上组、不带组员：%s %+v", inc.ID, inc.CoGroup)
		}
	}
}
