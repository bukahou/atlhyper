package incident

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

func tl(at time.Time, eventType, detail string) *database.AIOpsIncidentTimeline {
	return &database.AIOpsIncidentTimeline{Timestamp: at, EventType: eventType, Detail: detail}
}

// 异常时长 = 开始 → 最后一段的恢复时刻；48h 观察期不算进去
func TestActiveWindow(t *testing.T) {
	t0 := time.Date(2026, 10, 14, 18, 21, 34, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }

	cases := []struct {
		name          string
		timeline      []*database.AIOpsIncidentTimeline
		wantEnd       time.Time
		wantRecovered bool
	}{
		{"正常恢复", []*database.AIOpsIncidentTimeline{
			tl(at(0), aiops.TimelineStateChange, "状态变更: healthy → warning"),
			tl(at(6), aiops.TimelineStateChange, "状态变更 → incident (风险 56)"),
			tl(at(18), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 0)"),
		}, at(18), true},
		{"复发后再恢复：取最后一段", []*database.AIOpsIncidentTimeline{
			tl(at(18), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 0)"),
			tl(at(40), aiops.TimelineRecurrence, "复发 (风险 48)"),
			tl(at(55), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 0)"),
			tl(at(0), aiops.TimelineStateChange, "状态变更: healthy → warning"), // 乱序输入也要按时间处理
		}, at(55), true},
		{"复发后仍在异常", []*database.AIOpsIncidentTimeline{
			tl(at(18), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 0)"),
			tl(at(40), aiops.TimelineRecurrence, "复发 (风险 48)"),
		}, time.Time{}, false},
		{"仍在异常", []*database.AIOpsIncidentTimeline{
			tl(at(0), aiops.TimelineStateChange, "状态变更: healthy → warning"),
		}, time.Time{}, false},
		{"旧数据：recovery 以 state_change 记录", []*database.AIOpsIncidentTimeline{
			tl(at(0), aiops.TimelineStateChange, "状态变更: healthy → warning"),
			tl(at(18), aiops.TimelineStateChange, "状态变更 → recovery (风险 0)"),
		}, at(18), true},
	}
	for _, c := range cases {
		end, recovered := ActiveWindow(c.timeline)
		if recovered != c.wantRecovered || !end.Equal(c.wantEnd) {
			t.Errorf("%s: got (%v, %v), want (%v, %v)", c.name, end, recovered, c.wantEnd, c.wantRecovered)
		}
	}
}

// 异常结束取「风险回落」那一刻；没有这一条的旧数据仍取进入恢复观察的时刻（阳性对照）。进入恢复观察的时刻不变
func TestAnomalyEnd_PrefersRiskCleared(t *testing.T) {
	t0 := time.Date(2026, 10, 14, 18, 21, 34, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	withCleared := []*database.AIOpsIncidentTimeline{
		tl(at(0), aiops.TimelineStateChange, "状态变更: healthy → warning"),
		tl(at(30), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 6)"),
		tl(at(20), aiops.TimelineRiskCleared, ""),
	}
	if end, ok := AnomalyEnd(withCleared); !ok || !end.Equal(at(20)) {
		t.Errorf("应取风险回落 %v，实际 %v %v", at(20), end, ok)
	}
	if end, ok := ActiveWindow(withCleared); !ok || !end.Equal(at(30)) {
		t.Errorf("进入恢复观察仍是 %v，实际 %v", at(30), end)
	}
	legacy := []*database.AIOpsIncidentTimeline{withCleared[0], withCleared[1]}
	if end, ok := AnomalyEnd(legacy); !ok || !end.Equal(at(30)) {
		t.Errorf("旧数据取进入恢复观察 %v，实际 %v", at(30), end)
	}
	recurred := append(append([]*database.AIOpsIncidentTimeline{}, withCleared...), tl(at(50), aiops.TimelineRecurrence, "复发 (风险 30)"))
	if _, ok := AnomalyEnd(recurred); ok {
		t.Error("复发之后还在异常中")
	}
	again := append(recurred, tl(at(61), aiops.TimelineRiskCleared, ""), tl(at(71), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 3)"))
	if end, ok := AnomalyEnd(again); !ok || !end.Equal(at(61)) {
		t.Errorf("最后一段的风险回落 %v，实际 %v", at(61), end)
	}
	segs := SegmentsOf(aiops.Incident{StartedAt: at(0), State: aiops.StateRecovery, Recurrence: 1}, again)
	if len(segs) != 2 || !segs[0].EndedAt.Equal(at(20)) || !segs[1].EndedAt.Equal(at(61)) {
		t.Errorf("两段各止于风险回落：%+v", segs)
	}
	if item := TimelineItemOf(withCleared[2]); item.Kind != aiops.TimelineItemRiskCleared || item.Risk != nil {
		t.Errorf("展示为风险回落：%+v", item)
	}
}
