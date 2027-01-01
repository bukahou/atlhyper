package investigation

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 开立即升级（告警条件、自带检测同一步发出开立与升级，时刻相同）：同一起只排一次自动调查，按开立排；
// 对照：之后另一步的升级、开立时只有一个弱信号、升级时严重度变了、开立没排上（队列满）的，升级照常排
func TestOnIncidentTransition_OpenedAndEscalatedTogetherQueuedOnce(t *testing.T) {
	at := time.Date(2026, 12, 1, 8, 5, 0, 0, time.UTC)
	tr := func(kind aiops.TransitionKind, sev string, when time.Time) aiops.IncidentTransition {
		return aiops.IncidentTransition{Kind: kind, IncidentID: "inc-1", Severity: sev, At: when}
	}
	queued := func(e *Enricher) []string {
		var out []string
		for len(e.bgTrigger.queue) > 0 {
			out = append(out, (<-e.bgTrigger.queue).Trigger)
		}
		return out
	}
	cases := []struct {
		name     string
		capacity int
		created  aiops.IncidentTransition
		weak     bool
		escalate aiops.IncidentTransition
		want     []string
	}{
		{"同一步开立即升级：只排开立", 4, tr(aiops.TransitionCreated, "critical", at), false, tr(aiops.TransitionEscalated, "critical", at),
			[]string{aiops.TriggerIncidentCreated}},
		{"之后另一步升级：照常排", 4, tr(aiops.TransitionCreated, "high", at), false, tr(aiops.TransitionEscalated, "high", at.Add(30*time.Second)),
			[]string{aiops.TriggerIncidentCreated, aiops.TriggerStateEscalated}},
		{"开立时只有一个弱信号：升级照常排", 4, tr(aiops.TransitionCreated, "high", at), true, tr(aiops.TransitionEscalated, "high", at),
			[]string{aiops.TriggerIncidentCreated, aiops.TriggerStateEscalated}},
		{"升级时严重度变了：照常排", 4, tr(aiops.TransitionCreated, "medium", at), false, tr(aiops.TransitionEscalated, "critical", at),
			[]string{aiops.TriggerIncidentCreated, aiops.TriggerStateEscalated}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := &Enricher{bgTrigger: &backgroundTrigger{queue: make(chan triggerEvent, c.capacity)}}
			c.created.WeakOpening = c.weak
			e.OnIncidentTransition(c.created)
			e.OnIncidentTransition(c.escalate)
			if got := queued(e); len(got) != len(c.want) || (len(got) > 0 && got[0] != c.want[0]) || (len(got) > 1 && got[1] != c.want[1]) {
				t.Fatalf("排进队列的 = %v，want %v", got, c.want)
			}
		})
	}

	// 开立没排上（队列满）：同一步的升级不当成已排，照常排
	e := &Enricher{bgTrigger: &backgroundTrigger{queue: make(chan triggerEvent, 1)}}
	e.bgTrigger.queue <- triggerEvent{IncidentID: "other"}
	e.OnIncidentTransition(tr(aiops.TransitionCreated, "critical", at))
	<-e.bgTrigger.queue
	e.OnIncidentTransition(tr(aiops.TransitionEscalated, "critical", at))
	if got := queued(e); len(got) != 1 || got[0] != aiops.TriggerStateEscalated {
		t.Fatalf("开立没排上时升级照常排，实际 %v", got)
	}
}
