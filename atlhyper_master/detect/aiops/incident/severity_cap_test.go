package incident

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 严重度封顶：落一条时间线（结构化），同一起再来一次（重启后状态机重报）不重复；读回是 severity_capped，带封顶的内容
func TestApplyTransition_SeverityCappedOncePerIncident(t *testing.T) {
	s, repo := openSQLiteStore(t)
	ctx := context.Background()
	risk := workloadRisk(podRisk(podA, 1.0))
	capped := &aiops.SeverityCap{Reason: aiops.SeverityCapOldVersionServing, RiskSeverity: "critical", Ceiling: "high", Available: 2, Desired: 2}
	high := func(tr *aiops.IncidentTransition) { tr.Severity = "high" }
	withCap := func(tr *aiops.IncidentTransition) { tr.Severity, tr.SeverityCap = "high", capped }

	s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, risk, high), risk)
	s.ApplyTransition(ctx, change(aiops.TransitionSeverityCapped, transitionEpoch.Add(time.Second), risk, withCap), risk)
	s.ApplyTransition(ctx, change(aiops.TransitionSeverityCapped, transitionEpoch.Add(time.Hour), risk, withCap), risk)

	rows, err := repo.GetTimeline(ctx, "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range rows {
		if r.EventType == aiops.TimelineSeverityCapped {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("封顶记了 %d 条，want 1", n)
	}
	detail := loadDetail(t, s)
	if detail.Severity != "high" {
		t.Errorf("事件的严重度 %s，want high", detail.Severity)
	}
	var item *aiops.IncidentTimelineItem
	for i := range detail.TimelineView {
		if detail.TimelineView[i].Kind == aiops.TimelineItemSeverityCapped {
			item = &detail.TimelineView[i]
		}
	}
	if item == nil || item.Cap == nil || *item.Cap != *capped || item.Severity != "high" || item.Risk != nil || !item.At.Equal(transitionEpoch.Add(time.Second)) {
		t.Fatalf("读回：%+v", item)
	}
}

// 读不出来的详情按原文给（不丢）
func TestBuildTimelineView_SeverityCappedUnreadable(t *testing.T) {
	view := BuildTimelineView([]*aiops.IncidentTimeline{entry(0, aiops.TimelineSeverityCapped, "不是 JSON")})
	if len(view) != 1 || view[0].Kind != aiops.TimelineItemNote || view[0].Cap != nil || view[0].Detail != "" || view[0].Reason != TimelineReasonUnreadable {
		t.Fatalf("%+v", view)
	}
}
