package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

type fakeClearing map[string][2]time.Time

func (f fakeClearing) ClearingOf(_, _, incidentID string) (time.Time, time.Time, bool) {
	v, ok := f[incidentID]
	return v[0], v[1], ok
}

// 风险已回落、正在确认的事件：补上回落时刻、到期时刻与还要等几秒，出问题的时长只算到回落；其余不动
func TestWithClearing(t *testing.T) {
	now := time.Date(2026, 1, 1, 11, 30, 0, 0, time.UTC)
	start := now.Add(-28 * time.Minute)
	since := now.Add(-5 * time.Minute)
	clearing := &aiops.Incident{ID: "a", State: aiops.StateIncident, StartedAt: start, DurationS: 28 * 60}
	clearing.ActiveSeconds = 28 * 60
	ongoing := &aiops.Incident{ID: "b", State: aiops.StateWarning, StartedAt: start, DurationS: 28 * 60}
	ongoing.ActiveSeconds = 28 * 60
	recovered := &aiops.Incident{ID: "c", State: aiops.StateRecovery, StartedAt: start, DurationS: 600}
	recovered.ActiveSeconds = 600
	reader := fakeClearing{"a": {since, since.Add(10 * time.Minute)}, "c": {since, since.Add(10 * time.Minute)}}

	withClearing(reader, []*aiops.Incident{clearing, ongoing, recovered}, now)

	c := clearing.Clearing
	if c == nil || !c.Since.Equal(since) || !c.ConfirmAt.Equal(since.Add(10*time.Minute)) || c.RemainingSeconds != 300 {
		t.Fatalf("确认中：%+v", c)
	}
	if clearing.DurationS != 23*60 || clearing.ActiveSeconds != 23*60 {
		t.Errorf("时长算到回落：%d / %d", clearing.DurationS, clearing.ActiveSeconds)
	}
	// 阳性对照：没在确认的照旧
	if ongoing.Clearing != nil || ongoing.DurationS != 28*60 || ongoing.ActiveSeconds != 28*60 {
		t.Errorf("没在确认的不动：%+v", ongoing)
	}
	if recovered.Clearing != nil || recovered.DurationS != 600 {
		t.Errorf("恢复观察中的不给：%+v", recovered)
	}
}
