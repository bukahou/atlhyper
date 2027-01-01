package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// conditionClearingStub 只认一起事件的回落进度（条件与自带检测那一处的样子）
type conditionClearingStub struct {
	incidentID       string
	since, confirmAt time.Time
}

func (f conditionClearingStub) ClearingOf(_, _, incidentID string) (time.Time, time.Time, bool) {
	if incidentID != f.incidentID {
		return time.Time{}, time.Time{}, false
	}
	return f.since, f.confirmAt, true
}

// 条件与自带检测开的事件：接上它们的回落进度后，事件页与状态机的事件同一个判断（带 Clearing、累计异常只算到回落），
// IncidentClearingSince 也认它；没接时与原来一样什么都不补
func TestClearing_ConditionIncidents(t *testing.T) {
	opened := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
	now := opened.Add(2 * time.Minute)
	src := conditionClearingStub{incidentID: "inc-probe", since: opened.Add(30 * time.Second), confirmAt: opened.Add(630 * time.Second)}
	inc := func() *aiops.Incident {
		return &aiops.Incident{ID: "inc-probe", ClusterID: "c1", Subject: "_cluster/host/shop.example.com", State: aiops.StateIncident, DurationS: 120,
			IncidentEpisodes: aiops.IncidentEpisodes{ActiveSeconds: 120}}
	}

	bare := &engine{}
	plain := inc()
	withClearing(bare.clearing(), []*aiops.Incident{plain}, now)
	if plain.Clearing != nil || plain.ActiveSeconds != 120 {
		t.Fatalf("没接时不补：%+v %d", plain.Clearing, plain.ActiveSeconds)
	}

	e := &engine{}
	e.SetConditionClearing(src)
	got := inc()
	withClearing(e.clearing(), []*aiops.Incident{got}, now)
	if got.Clearing == nil || !got.Clearing.Since.Equal(src.since) || got.ActiveSeconds != 30 || got.DurationS != 30 {
		t.Fatalf("接上后带回落、累计异常只算到回落：%+v active=%d dur=%d", got.Clearing, got.ActiveSeconds, got.DurationS)
	}
	if since, ok := e.IncidentClearingSince("c1", got.Subject, "inc-probe"); !ok || !since.Equal(src.since) {
		t.Fatalf("IncidentClearingSince 同一个判断：%v %v", since, ok)
	}
	if _, ok := e.IncidentClearingSince("c1", got.Subject, "inc-other"); ok {
		t.Fatal("别的事件不算")
	}
}
