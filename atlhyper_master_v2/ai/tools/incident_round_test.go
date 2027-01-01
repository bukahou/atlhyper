package tools

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 复发过的事件：列表里除了共几段、最后一段的开始，还给这一轮的起点与从第几段起（判断什么时候开始按它）
func TestIncidentRow_Round(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 7, 3, 0, 0, time.UTC)
	round, last := t0.Add(4*time.Hour), t0.Add(6*time.Hour)
	inc := &aiops.Incident{ID: "inc-1", StartedAt: t0, Recurrence: 7, State: aiops.StateRecovery}
	inc.IncidentEpisodes = aiops.IncidentEpisodes{LastActiveAt: last, Episodes: 8, RoundStartedAt: round, RoundFirstEpisode: 2}
	row := incidentRow(inc)
	if row["segments"] != 8 || row["segmentStartedAt"] != last || row["roundStartedAt"] != round || row["roundFirstSegment"] != 2 {
		t.Errorf("这一轮：%v", row)
	}

	once := &aiops.Incident{ID: "inc-2", StartedAt: t0}
	once.IncidentEpisodes = aiops.IncidentEpisodes{LastActiveAt: t0, Episodes: 1, RoundStartedAt: t0, RoundFirstEpisode: 1}
	if _, ok := incidentRow(once)["roundStartedAt"]; ok {
		t.Error("没复发过的不给（就是 startedAt）")
	}
}
