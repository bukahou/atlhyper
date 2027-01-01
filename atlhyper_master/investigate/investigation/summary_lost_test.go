package investigation

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 失联关闭的事件：给模型的概要不写恢复时刻，写因失联关闭于何时、实际何时恢复不知道
func TestBuildSummary_LostClosed(t *testing.T) {
	t0 := time.Date(2026, 10, 14, 18, 0, 0, 0, time.FixedZone("JST", 9*3600))
	closedAt := t0.Add(9 * time.Hour)
	timeline := []*database.AIOpsIncidentTimeline{
		{Timestamp: t0, EventType: aiops.TimelineStateChange, Detail: "状态变更: healthy → warning"},
		{Timestamp: closedAt, EventType: aiops.TimelineStateChange, Detail: "事件已关闭: 主体长时间没有数据"},
	}
	lost := &database.AIOpsIncident{ID: "inc-1", State: "stable", Severity: "medium", StartedAt: t0, ResolvedAt: &closedAt,
		CloseReason: aiops.CloseReasonStale, DurationS: int64(9 * time.Hour / time.Second)}
	got := buildSummary(lost, timeline)
	for _, want := range []string{"因失联关闭于 2026-10-15T03:00:00+09:00", "实际何时恢复不知道"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
	for _, bad := range []string{"已恢复", "已关闭（"} {
		if strings.Contains(got, bad) {
			t.Errorf("不得写 %q：\n%s", bad, got)
		}
	}

	// 对照：观察期满关闭的照旧写异常持续与关闭时刻
	timeline = append(timeline[:1], &database.AIOpsIncidentTimeline{Timestamp: t0.Add(17 * time.Minute), EventType: aiops.TimelineRecoveryStarted, Detail: "状态变更 → recovery"})
	ok := &database.AIOpsIncident{ID: "inc-2", State: "stable", Severity: "medium", StartedAt: t0, ResolvedAt: &closedAt,
		CloseReason: aiops.CloseReasonRecovered, DurationS: 17 * 60}
	got = buildSummary(ok, timeline)
	for _, want := range []string{"异常持续: 17 分钟", "当前: 已关闭（2026-10-15T03:00:00+09:00）", "状态: 已恢复"} {
		if !strings.Contains(got, want) {
			t.Errorf("观察期满关闭的缺 %q：\n%s", want, got)
		}
	}
}

// 历史相似事件里失联关闭的：不写持续多久（算到关闭时刻的时长不是异常时长）
func TestBuildHistorical_LostClosed(t *testing.T) {
	t0 := time.Date(2026, 10, 14, 18, 0, 0, 0, time.UTC)
	got := buildHistorical([]*database.AIOpsIncident{
		{ID: "inc-1", StartedAt: t0, RootCause: "shop/pod/checkout-1", DurationS: 9 * 3600, CloseReason: aiops.CloseReasonStale},
		{ID: "inc-2", StartedAt: t0, RootCause: "shop/pod/checkout-2", DurationS: 600, CloseReason: aiops.CloseReasonRecovered},
	}, 2)
	if !strings.Contains(got, "因失联关闭，持续多久不知道") || strings.Contains(got, "持续 9") || !strings.Contains(got, "持续 10 分钟") {
		t.Errorf("历史事件：\n%s", got)
	}
}

// 复发过、最后因失联关闭的：最后一段没记下回落，不拿关闭时刻当它的结束；前面恢复过的段照旧写起止
func TestBuildSummary_LostClosedAfterRecurrence(t *testing.T) {
	t0 := time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	closedAt := at(500)
	timeline := []*database.AIOpsIncidentTimeline{
		{Timestamp: at(10), EventType: aiops.TimelineRecoveryStarted, Detail: "状态变更 → recovery"},
		{Timestamp: at(30), EventType: aiops.TimelineRecurrence, Detail: "复发"},
	}
	inc := &database.AIOpsIncident{ID: "inc-1", State: "stable", Severity: "medium", StartedAt: t0, ResolvedAt: &closedAt, Recurrence: 1,
		CloseReason: aiops.CloseReasonStale, DurationS: 500 * 60}
	got := buildSummary(inc, timeline)
	if want := "第 2 段: 2026-10-14T09:30:00+00:00 → 不知道何时结束（2026-10-14T17:20:00+00:00 因失联关闭）"; !strings.Contains(got, want) {
		t.Errorf("缺 %q：\n%s", want, got)
	}
	if want := "第 1 段: 2026-10-14T09:00:00+00:00 → 2026-10-14T09:10:00+00:00（10 分钟）"; !strings.Contains(got, want) {
		t.Errorf("缺 %q：\n%s", want, got)
	}
	inc.CloseReason = aiops.CloseReasonRecovered
	if got := buildSummary(inc, timeline); !strings.Contains(got, "第 2 段: 2026-10-14T09:30:00+00:00 → 2026-10-14T17:20:00+00:00") {
		t.Errorf("对照：观察期满关闭的照旧：\n%s", got)
	}
}
