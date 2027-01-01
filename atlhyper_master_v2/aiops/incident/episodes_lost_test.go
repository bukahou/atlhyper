package incident

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 失联关闭的事件不知道何时结束：出问题的时长不给数（没复发过、复发过的都一样）
func TestActivityOf_LostClosedEndUnknown(t *testing.T) {
	t0 := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	closed := at(300)
	lost := aiops.Incident{StartedAt: at(0), State: aiops.StateStable, ResolvedAt: &closed, CloseReason: aiops.CloseReasonStale, DurationS: 300 * 60}
	if got := ActivityOf(lost, nil, at(400)); !got.EndUnknown || got.ActiveSeconds != 0 {
		t.Errorf("没复发过的失联关闭：%+v", got)
	}
	lost.Recurrence = 1
	timeline := []*database.AIOpsIncidentTimeline{
		tl(at(0), aiops.TimelineStateChange, "状态变更: healthy → warning"),
		tl(at(10), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 70)"),
		tl(at(20), aiops.TimelineRecurrence, "复发 (风险 70)"),
	}
	if got := ActivityOf(lost, timeline, at(400)); !got.EndUnknown || got.ActiveSeconds != 0 || got.Episodes != 2 {
		t.Errorf("复发过的失联关闭：%+v", got)
	}
}

// 对照：观察期满关闭的照旧给数（旧数据关闭原因为空串的也按观察期满算）
func TestActivityOf_RecoveredClosedKeepsDuration(t *testing.T) {
	t0 := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)
	closed := t0.Add(50 * time.Hour)
	for _, reason := range []string{aiops.CloseReasonRecovered, ""} {
		inc := aiops.Incident{StartedAt: t0, State: aiops.StateStable, ResolvedAt: &closed, CloseReason: reason, DurationS: 1200}
		if got := ActivityOf(inc, nil, closed); got.EndUnknown || got.ActiveSeconds != 1200 {
			t.Errorf("关闭原因 %q：%+v", reason, got)
		}
	}
}
