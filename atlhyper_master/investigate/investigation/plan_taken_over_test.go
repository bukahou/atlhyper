package investigation

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 对象被别处接管而停下：给模型的方案与时间线都写明是谁；方案里的时刻按读的人的时区写
func TestPlanText_TakenOver(t *testing.T) {
	by := &model.PlanTakenOver{Kind: model.PlanTakenByWriter, By: "kubectl-edit", At: "2026-12-01T05:03:00Z"}
	p := &model.ActionPlan{Title: "t", Status: model.PlanFailed, Change: model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "checkout"}},
		Steps: []model.PlanStep{{At: "2026-12-01T05:03:30Z", Status: model.PlanFailed, Actor: "atlhyper", Code: model.PlanCodeChangedElsewhere, TakenOver: by}}}
	text := buildPlans([]*model.ActionPlan{p}, time.FixedZone("JST", 9*3600))
	if !strings.Contains(text, "kubectl-edit") || !strings.Contains(text, "14:03") {
		t.Errorf("方案：%s", text)
	}
	line := planTimelineText(aiops.IncidentTimelineItem{Kind: aiops.TimelinePlanFailed, Plan: &aiops.IncidentTimelinePlan{Change: model.ChangeSetResources, Code: model.PlanCodeChangedElsewhere, TakenOver: by}})
	if !strings.Contains(line, "kubectl-edit") {
		t.Errorf("时间线：%s", line)
	}
	for _, kind := range model.PlanTakenKinds {
		if got := model.PlanTakenOverText(&model.PlanTakenOver{Kind: kind, By: "x"}, ""); strings.Contains(got, "未登记") || strings.Contains(got, "  ") {
			t.Errorf("%s 要有说法：%q", kind, got)
		}
	}
}
