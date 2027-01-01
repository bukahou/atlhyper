package postmortem

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 失联关闭的事件：没有恢复时间（关闭时刻不是恢复时刻）
func TestComputeTimes_LostClosedHasNoRecovery(t *testing.T) {
	d := detail(aiops.StateStable, "critical")
	closedAt := t0.Add(9 * time.Hour)
	d.ResolvedAt, d.CloseReason, d.DurationS = &closedAt, aiops.CloseReasonStale, int64(9*time.Hour/time.Second)
	tm := computeTimes(d, t0.Add(5*time.Minute))
	if tm.RecoverSeconds != nil {
		t.Errorf("失联关闭的不算恢复：%d", secs(tm.RecoverSeconds))
	}
	if tm.LostClosedAt == nil || *tm.LostClosedAt != closedAt.UTC().Format(time.RFC3339) {
		t.Errorf("记下失联关闭的时刻：%v", tm.LostClosedAt)
	}
	if secs(tm.DetectSeconds) != 120 || secs(tm.NotifySeconds) != 180 || secs(tm.AckSeconds) != 240 {
		t.Errorf("另三个时间不变：%d %d %d", secs(tm.DetectSeconds), secs(tm.NotifySeconds), secs(tm.AckSeconds))
	}

	// 对照：观察期满关闭的（含关闭原因没记下的旧数据）照旧按开立 → 风险回落
	for _, reason := range []string{aiops.CloseReasonRecovered, ""} {
		ok := detail(aiops.StateStable, "critical")
		ok.ResolvedAt, ok.CloseReason = &closedAt, reason
		if tm := computeTimes(ok, t0.Add(5*time.Minute)); secs(tm.RecoverSeconds) != 780 || tm.LostClosedAt != nil {
			t.Errorf("关闭原因 %q：恢复 %d %v", reason, secs(tm.RecoverSeconds), tm.LostClosedAt)
		}
	}
}

// 转交后对方点「我来处理」：复盘的「接手」按接手那一刻算（转交那一刻不算接手）
func TestComputeTimes_AckIsAcceptNotHandoff(t *testing.T) {
	d := detail(aiops.StateStable, "critical")
	notified := t0.Add(5 * time.Minute)
	d.Timeline = []*aiops.IncidentTimeline{
		{Timestamp: t0.Add(8 * time.Minute), EventType: aiops.TimelineHandedOff, Detail: `{"actor":"alice","to":"bob"}`},
		{Timestamp: t0.Add(20 * time.Minute), EventType: aiops.TimelineClaimed, Detail: `{"actor":"bob","accepted":true}`},
	}
	if tm := computeTimes(d, notified); secs(tm.AckSeconds) != 15*60 {
		t.Errorf("接手 = 通知 → 对方接手：%v", secs(tm.AckSeconds))
	}
}
