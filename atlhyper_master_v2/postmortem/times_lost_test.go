package postmortem

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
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
