package investigation

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 反复的事件：07:03 那一段 7 分钟就恢复（与后面隔了 4 小时，另一次故障）；11:11 起各段之间都不到 1 小时（同一轮），最后一段 11:37 开始
func recurredIncident() (*database.AIOpsIncident, []*database.AIOpsIncidentTimeline, time.Time) {
	t0 := time.Date(2026, 12, 7, 7, 3, 0, 0, time.UTC)
	round := time.Date(2026, 12, 7, 11, 11, 0, 0, time.UTC)
	last := time.Date(2026, 12, 7, 11, 37, 0, 0, time.UTC)
	inc := &database.AIOpsIncident{ID: "inc-1", ClusterID: "c1", State: "incident", Severity: "high", StartedAt: t0, DurationS: int64(last.Add(20*time.Minute).Sub(t0) / time.Second), Recurrence: 2,
		Subject: "shop/ingress/web", Source: database.IncidentSourceDetector}
	timeline := []*database.AIOpsIncidentTimeline{
		{Timestamp: t0, EventType: aiops.TimelineStateChange, Detail: "状态变更: healthy → warning"},
		{Timestamp: t0.Add(7 * time.Minute), EventType: aiops.TimelineRecoveryStarted, Detail: "状态变更 → recovery (风险 50)"},
		{Timestamp: round, EventType: aiops.TimelineRecurrence, Detail: "复发 (风险 50)"},
		{Timestamp: round.Add(9 * time.Minute), EventType: aiops.TimelineRecoveryStarted, Detail: "状态变更 → recovery (风险 50)"},
		{Timestamp: last, EventType: aiops.TimelineRecurrence, Detail: "复发 (风险 50)"},
	}
	return inc, timeline, round
}

// 调查的上下文写明最早什么时候开始、这一轮从什么时候开始（第几段到第几段）、最后一段什么时候开始、各段的起止；
// 「什么时候开始、哪些变更在它之前」以这一轮的起点为准
func TestBuildSummary_RecurredNamesRound(t *testing.T) {
	inc, timeline, _ := recurredIncident()
	got := buildSummary(inc, timeline)
	for _, want := range []string{
		"最早开始: 2026-12-07T07:03:00+00:00",
		"共 3 段",
		"这一轮开始: 2026-12-07T11:11:00+00:00（第 2–3 段",
		"以这一轮的开始为准",
		"最后一段开始: 2026-12-07T11:37:00+00:00（第 3 段）",
		"第 1 段: 2026-12-07T07:03:00+00:00 → 2026-12-07T07:10:00+00:00（7 分钟）",
		"第 2 段: 2026-12-07T11:11:00+00:00 → 2026-12-07T11:20:00+00:00（9 分钟）",
		"第 3 段: 2026-12-07T11:37:00+00:00 → 还在异常中",
		"这一轮: 第 2–3 段",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
	for _, bad := range []string{"开始时间: 2026-12-07T07:03:00+00:00", "以这一段的开始为准"} {
		if strings.Contains(got, bad) {
			t.Errorf("不该有 %q：\n%s", bad, got)
		}
	}
}

// 这一轮只有最后一段（与上一段隔了 1 小时以上）：不另写「最后一段开始」
func TestBuildSummary_RoundIsLastSegment(t *testing.T) {
	inc, timeline, round := recurredIncident()
	inc.Recurrence = 1
	inc.DurationS = int64(round.Add(9*time.Minute).Sub(inc.StartedAt) / time.Second)
	got := buildSummary(inc, timeline[:4])
	if !strings.Contains(got, "这一轮开始: 2026-12-07T11:11:00+00:00（第 2 段") || strings.Contains(got, "最后一段开始") {
		t.Errorf("这一轮只有第 2 段：\n%s", got)
	}
}

// 按时间关联的证据（K8s event、同时段的其他事件）窗口按这一轮的起点算，往前留的余量不变
func TestEvidenceWindows_FollowRound(t *testing.T) {
	inc, timeline, round := recurredIncident()
	now := round.Add(time.Hour)
	from, to := eventWindow(inc, timeline, now)
	if !from.Equal(round.Add(-15*time.Minute)) || !to.Equal(now) {
		t.Errorf("K8s event 窗口：%v → %v", from, to)
	}
	if got := roundStart(inc, timeline); !got.Equal(round) {
		t.Errorf("这一轮的起点：%v", got)
	}

	single := &database.AIOpsIncident{ID: "inc-2", State: "incident", StartedAt: round}
	if got := roundStart(single, timeline[:1]); !got.Equal(round) {
		t.Errorf("没复发过：就是事件的开始 %v", got)
	}
}

// 时长与段数由后端算好：全程与这一轮各给跨度与累计（跨度含中间已恢复的时间，累计是各段相加），写明哪个是哪个
func TestBuildSummary_SpanAndActiveFromBackend(t *testing.T) {
	inc, timeline, round := recurredIncident()
	end := time.Date(2026, 12, 7, 11, 57, 0, 0, time.UTC)
	timeline = append(timeline, &database.AIOpsIncidentTimeline{Timestamp: end, EventType: aiops.TimelineRecoveryStarted, Detail: "状态变更 → recovery (风险 50)"})
	inc.State = "recovery"
	got := buildSummary(inc, timeline)
	spanAll := formatDuration(int64(end.Sub(inc.StartedAt) / time.Second)) // 07:03 → 11:57
	activeAll := formatDuration(int64((7 + 9 + 20) * 60))                  // 7 + 9 + 20 分钟
	spanRound := formatDuration(int64(end.Sub(round) / time.Second))       // 11:11 → 11:57
	activeRound := formatDuration(int64((9 + 20) * 60))
	for _, want := range []string{
		"全程: 共 3 段；跨度 " + spanAll + "（最早开始 → 最后一段回落 2026-12-07T11:57:00+00:00",
		"累计异常 " + activeAll + "（各段相加",
		"这一轮: 第 2–3 段（2 段）；跨度 " + spanRound + "；累计异常 " + activeRound,
		"跨度不等于累计",
		"当前: 恢复观察期",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
}
