package repo_test

import (
	"context"
	"fmt"
	"maps"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 只认给出的那几起、那一类；给的事件多到要分几次查时，每一次查到的都算
func TestAIOpsIncidentHavingTimeline(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	for id, eventTypes := range map[string][]string{"first": {"recurrence", "recurrence"}, "opened": {"state_change"}, "last": {"recurrence"}, "not-asked": {"recurrence"}} {
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", State: "incident", Severity: "high", Subject: "shop/deployment/checkout", StartedAt: at, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
		for i, eventType := range eventTypes {
			if err := db.AIOpsIncident.AddTimeline(ctx, &database.AIOpsIncidentTimeline{IncidentID: id, Timestamp: at.Add(time.Duration(i) * time.Minute), EventType: eventType, Detail: "{}"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	ask := []string{"first", "opened"}
	for i := range 600 {
		ask = append(ask, fmt.Sprintf("none-%d", i))
	}
	ask = append(ask, "last")
	got, err := db.AIOpsIncident.HavingTimeline(ctx, ask, "recurrence")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]bool{"first": true, "last": true}; !maps.Equal(got, want) {
		t.Errorf("有过复发的是 %v，应为 %v", got, want)
	}
}
