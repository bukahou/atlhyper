package enricher

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
)

// 复发过的事件：07:03 那一段 7 分钟就恢复，11:11 起是另一段（同一起事件，复发）
func recurredIncident() (*database.AIOpsIncident, []*database.AIOpsIncidentTimeline, time.Time) {
	t0 := time.Date(2026, 12, 7, 7, 3, 0, 0, time.UTC)
	seg := time.Date(2026, 12, 7, 11, 11, 0, 0, time.UTC)
	inc := &database.AIOpsIncident{ID: "inc-1", ClusterID: "c1", State: "incident", Severity: "high", StartedAt: t0, DurationS: int64(seg.Add(20*time.Minute).Sub(t0) / time.Second), Recurrence: 1,
		Subject: "shop/ingress/web", Source: database.IncidentSourceDetector}
	timeline := []*database.AIOpsIncidentTimeline{
		{Timestamp: t0, EventType: aiops.TimelineStateChange, Detail: "状态变更: healthy → warning"},
		{Timestamp: t0.Add(7 * time.Minute), EventType: aiops.TimelineRecoveryStarted, Detail: "状态变更 → recovery (风险 50)"},
		{Timestamp: seg, EventType: aiops.TimelineRecurrence, Detail: "复发 (风险 50)"},
	}
	return inc, timeline, seg
}

// 调查的上下文写明最早什么时候开始、现在第几段、这一段从什么时候开始、前几段各自的起止；「事件开始」按这一段
func TestBuildSummary_RecurredNamesCurrentSegment(t *testing.T) {
	inc, timeline, _ := recurredIncident()
	got := buildSummary(inc, timeline)
	for _, want := range []string{
		"最早开始: 2026-12-07 07:03:00",
		"现在是第 2 段",
		"这一段开始: 2026-12-07 11:11:00",
		"第 1 段: 07:03:00 → 07:10:00（7 分钟）",
		"以这一段的开始为准",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
	if strings.Contains(got, "开始时间: 2026-12-07 07:03:00") {
		t.Errorf("复发过的不再只写最早那次当「开始时间」：\n%s", got)
	}
}

// 按时间关联的证据（K8s event、同时段的其他事件）窗口按这一段的开始算，往前留的余量不变
func TestEvidenceWindows_FollowCurrentSegment(t *testing.T) {
	inc, timeline, seg := recurredIncident()
	now := seg.Add(20 * time.Minute)
	from, to := eventWindow(inc, timeline, now)
	if !from.Equal(seg.Add(-eventWindowBefore)) || !to.Equal(now) {
		t.Errorf("K8s event 窗口：%v → %v", from, to)
	}
	if got := segmentStart(inc, timeline); !got.Equal(seg) {
		t.Errorf("这一段的开始：%v", got)
	}

	single := &database.AIOpsIncident{ID: "inc-2", State: "incident", StartedAt: seg}
	if got := segmentStart(single, timeline[:1]); !got.Equal(seg) {
		t.Errorf("没复发过：就是事件的开始 %v", got)
	}
}
