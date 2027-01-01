package tools

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 「这起为什么还开着、会不会自己好」：查一起事件时答得出，时刻随别的时刻一起换到问的人的时区
func TestIncidentDetail_NextStep(t *testing.T) {
	at := time.Date(2026, 12, 25, 1, 55, 0, 0, time.UTC)
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", Source: database.IncidentSourceDetected, State: aiops.StateIncident, StartedAt: at, EscalatedAt: &at}}
	detail.Clearing = aiops.NewIncidentClearing(at.Add(20*time.Minute), at.Add(30*time.Minute), at.Add(21*time.Minute))
	row := incidentRowWithNextStep(detail)
	text, _ := row["nextStep"].(string)
	if !strings.Contains(text, "已经回落（从 2026-12-25T02:15:00+00:00 起）") || !strings.Contains(text, "观察 48 小时") || row["id"] == nil && row["incidentId"] == nil {
		t.Errorf("%v", row)
	}
	detail.State, detail.ResolvedAt, detail.Clearing = aiops.StateStable, &at, nil
	if _, has := incidentRowWithNextStep(detail)["nextStep"]; has {
		t.Error("已关闭的不带")
	}
}
