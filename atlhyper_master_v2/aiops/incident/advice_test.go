package incident

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

func TestAdviceStatusOf(t *testing.T) {
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	recoveredAt := start.Add(20 * time.Minute)
	resolvedAt := recoveredAt.Add(48 * time.Hour)
	recurredAt := start.Add(3 * time.Hour)
	recovery := []*aiops.IncidentTimeline{{Timestamp: recoveredAt, EventType: aiops.TimelineRecoveryStarted}}
	before, after := start.Add(10*time.Minute), recoveredAt.Add(time.Minute)

	cases := []struct {
		name      string
		inc       aiops.Incident
		timeline  []*aiops.IncidentTimeline
		written   time.Time
		want      string
		wantSince time.Time
	}{
		{"还在异常中：照常", aiops.Incident{State: aiops.StateIncident, IncidentEpisodes: aiops.IncidentEpisodes{RoundStartedAt: start}}, nil, before, model.AdviceCurrent, time.Time{}},
		{"恢复观察中、结论写在恢复之前", aiops.Incident{State: aiops.StateRecovery, StartedAt: start}, recovery, before, model.AdviceRecovered, recoveredAt},
		{"恢复观察中、恢复之后才查的：照常", aiops.Incident{State: aiops.StateRecovery, StartedAt: start}, recovery, after, model.AdviceCurrent, time.Time{}},
		{"已关闭、结论写在恢复之前：从进入恢复观察算", aiops.Incident{State: aiops.StateStable, StartedAt: start, ResolvedAt: &resolvedAt}, recovery, before, model.AdviceClosed, recoveredAt},
		{"失联关闭（没记恢复）：从关闭时刻算", aiops.Incident{State: aiops.StateStable, StartedAt: start, ResolvedAt: &resolvedAt}, nil, before, model.AdviceClosed, resolvedAt},
		{"复发后又在异常中、结论是上一轮的", aiops.Incident{State: aiops.StateWarning, IncidentEpisodes: aiops.IncidentEpisodes{RoundStartedAt: recurredAt}}, nil, before, model.AdviceEarlierRound, recurredAt},
		{"复发后恢复：按复发之后那次恢复算",
			aiops.Incident{State: aiops.StateRecovery, StartedAt: start},
			append(append([]*aiops.IncidentTimeline{}, recovery...),
				&aiops.IncidentTimeline{Timestamp: recurredAt, EventType: aiops.TimelineRecurrence},
				&aiops.IncidentTimeline{Timestamp: recurredAt.Add(time.Hour), EventType: aiops.TimelineRecoveryStarted}),
			after, model.AdviceRecovered, recurredAt.Add(time.Hour)},
		{"恢复观察中但读不到恢复时刻：不说不适用", aiops.Incident{State: aiops.StateRecovery, StartedAt: start}, nil, before, model.AdviceCurrent, time.Time{}},
	}
	for _, c := range cases {
		got, since := AdviceStatusOf(c.inc, c.timeline, c.written)
		if got != c.want || !since.Equal(c.wantSince) {
			t.Errorf("%s：%s %v，want %s %v", c.name, got, since, c.want, c.wantSince)
		}
	}
}
