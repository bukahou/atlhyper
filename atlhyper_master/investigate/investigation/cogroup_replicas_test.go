package investigation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

func crashIncident(id, pod, group string, at time.Time) *database.AIOpsIncident {
	return &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "incident", Severity: "medium", Source: database.IncidentSourceDetected,
		Subject: "shop/pod/" + pod, RootCause: "shop/pod/" + pod, CoGroupID: group, StartedAt: at, CreatedAt: at}
}

// 组员不自动调查时，时间线那一条带上组的种类（页面按种类写成话）
func TestSkipGrouped_CarriesKind(t *testing.T) {
	db := openResumeDB(t)
	at := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	for _, inc := range []*database.AIOpsIncident{crashIncident("inc-1", "cache-0", "", at), crashIncident("inc-2", "cache-1", "", at.Add(time.Second))} {
		if err := db.AIOpsIncident.CreateIncident(t.Context(), inc); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AIOpsIncident.SetCoGroup(t.Context(), "inc-1", []string{"inc-1", "inc-2"}); err != nil {
		t.Fatal(err)
	}
	e := NewEnricher(db.AIOpsIncident, db.AIReport, newMockAIService("{}"))
	e.skipGrouped(context.Background(), "inc-2", "inc-1")
	timeline, err := db.AIOpsIncident.GetTimeline(t.Context(), "inc-2")
	if err != nil {
		t.Fatal(err)
	}
	var skip *aiops.InvestigationSkip
	var text string
	for _, row := range timeline {
		if row.EventType == aiops.TimelineInvestigationSkipped {
			skip, text = &aiops.InvestigationSkip{}, timelineText(row)
			if err := json.Unmarshal([]byte(row.Detail), skip); err != nil {
				t.Fatal(err)
			}
		}
	}
	if skip == nil || skip.Reason != aiops.InvestigationSkipGrouped || skip.GroupKind != model.CoGroupKindReplicas || skip.GroupSize != 2 {
		t.Fatalf("时间线的 grouped：%+v", skip)
	}
	if !strings.Contains(text, "同一组副本先后出同样的事") {
		t.Errorf("给模型的时间线写法：%s", text)
	}
}
