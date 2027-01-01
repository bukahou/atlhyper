package incident

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 这一轮与状态机判「同一起」从同一个恢复时刻量：第 9 分钟风险回落、第 19 分钟进入恢复观察、第 74 分钟再出问题，
// 状态机从第 19 分钟量（55 分钟 < 1 小时，并在同一起），这一轮也从第 1 段起（从风险回落量是 65 分钟，会错成新的一轮）。
// 对照：第 80 分钟再出问题（离进入恢复观察 61 分钟）⇒ 状态机另开，这一轮只有最后一段
func TestRoundStart_SameRecoveryMomentAsStateMachine(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 7, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	for _, c := range []struct {
		recurAt   int
		wantFirst int
	}{{74, 1}, {80, 2}} {
		timeline := []*database.AIOpsIncidentTimeline{
			tl(at(9), aiops.TimelineRiskCleared, "风险回落"),
			tl(at(19), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 50)"),
			tl(at(c.recurAt), aiops.TimelineRecurrence, "复发 (风险 50)"),
		}
		inc := aiops.Incident{StartedAt: at(0), State: aiops.StateIncident, Recurrence: 1}
		segs := SegmentsOf(inc, timeline)
		if len(segs) != 2 || segs[0].EndedAt == nil || !segs[0].EndedAt.Equal(at(9)) || segs[0].RecoveredAt == nil || !segs[0].RecoveredAt.Equal(at(19)) {
			t.Fatalf("第 %d 分钟复发：各段 %+v", c.recurAt, segs)
		}
		sameIncident := model.SameIncidentAfterRecovery(at(19), at(c.recurAt))
		got := ActivityOf(inc, timeline, at(c.recurAt+5))
		if got.RoundFirstEpisode != c.wantFirst || sameIncident != (c.wantFirst == 1) {
			t.Errorf("第 %d 分钟复发：这一轮从第 %d 段起，状态机判同一起 %v", c.recurAt, got.RoundFirstEpisode, sameIncident)
		}
		// 几段相加仍按异常结束（风险回落）算：第 1 段 9 分钟 + 第 2 段 5 分钟
		if got.ActiveSeconds != int64((9+5)*60) {
			t.Errorf("第 %d 分钟复发：几段相加 %d", c.recurAt, got.ActiveSeconds)
		}
	}
}
