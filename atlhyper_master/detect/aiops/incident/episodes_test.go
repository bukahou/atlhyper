package incident

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 复发三次的事件：实际出问题的时长是四段相加，不是开始到最后一次恢复
func TestActivityOf_RecurringSumsEpisodes(t *testing.T) {
	t0 := time.Date(2026, 1, 4, 2, 6, 1, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	inc := aiops.Incident{StartedAt: at(0), State: "recovery", Recurrence: 3, DurationS: int64((31*60 + 9) * 60)}
	timeline := []*database.AIOpsIncidentTimeline{
		tl(at(0), aiops.TimelineStateChange, "状态变更: healthy → warning"),
		tl(at(44), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 70)"),
		tl(at(1486), aiops.TimelineRecurrence, "复发 (风险 70)"),
		tl(at(1547), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 70)"),
		tl(at(1654), aiops.TimelineRecurrence, "复发 (风险 70)"),
		tl(at(1715), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 70)"),
		tl(at(1832), aiops.TimelineRecurrence, "复发 (风险 70)"),
		tl(at(1869), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 70)"),
	}
	got := ActivityOf(inc, timeline, at(3000))
	if got.Episodes != 4 {
		t.Fatalf("四段：%+v", got)
	}
	if want := int64((44 + 61 + 61 + 37) * 60); got.ActiveSeconds != want {
		t.Errorf("出问题的时长 = 四段相加 %d 秒，实际 %d", want, got.ActiveSeconds)
	}
	if !got.LastActiveAt.Equal(at(1832)) {
		t.Errorf("最近一次活动是最后一次复发 %v，实际 %v", at(1832), got.LastActiveAt)
	}
}

// 复发之后还在异常中：最后一段算到现在
func TestActivityOf_OngoingAfterRecurrence(t *testing.T) {
	t0 := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	inc := aiops.Incident{StartedAt: at(0), State: "incident", Recurrence: 1}
	timeline := []*database.AIOpsIncidentTimeline{
		tl(at(10), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 0)"),
		tl(at(100), aiops.TimelineRecurrence, "复发 (风险 48)"),
	}
	got := ActivityOf(inc, timeline, at(130))
	if got.Episodes != 2 || got.ActiveSeconds != int64(40*60) || !got.LastActiveAt.Equal(at(100)) {
		t.Errorf("两段：10 分钟 + 进行中 30 分钟，最近一次 = 复发时刻：%+v", got)
	}
}

// 没复发过：一段，时长沿用 durationS（不必读时间线），最近一次 = 开始
func TestActivityOf_SingleEpisodeUsesDuration(t *testing.T) {
	t0 := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)
	inc := aiops.Incident{StartedAt: t0, State: "stable", DurationS: 580}
	got := ActivityOf(inc, nil, t0.Add(48*time.Hour))
	if got.Episodes != 1 || got.ActiveSeconds != 580 || !got.LastActiveAt.Equal(t0) {
		t.Errorf("一段：%+v", got)
	}
}

// 失联关闭时还在异常中：段照旧止于关闭时刻（两段），但不知道何时结束，出问题的时长不给数
func TestActivityOf_StaleClosedEndsAtResolved(t *testing.T) {
	t0 := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	resolved := at(50)
	inc := aiops.Incident{StartedAt: at(0), State: "stable", Recurrence: 1, ResolvedAt: &resolved, CloseReason: "stale"}
	timeline := []*database.AIOpsIncidentTimeline{
		tl(at(10), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 0)"),
		tl(at(30), aiops.TimelineRecurrence, "复发 (风险 48)"),
	}
	got := ActivityOf(inc, timeline, at(500))
	if got.Episodes != 2 || got.ActiveSeconds != 0 || !got.EndUnknown {
		t.Errorf("两段、不给时长：%+v", got)
	}
}
