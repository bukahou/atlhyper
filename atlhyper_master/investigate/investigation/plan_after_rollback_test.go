package investigation

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 给模型的话写清改回去之后恢复没有：「已改回」不等于恢复了
func TestBuildPlans_AfterRollback(t *testing.T) {
	slow := 900.0
	base := func(result, code string, unmet ...model.PlanCriterionResult) *model.ActionPlan {
		return &model.ActionPlan{Title: "调大内存", Status: model.PlanRolledBack, AfterRollback: result, Change: model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "checkout"}},
			Steps: []model.PlanStep{
				{At: "2026-12-01T05:10:00Z", Status: model.PlanRolledBack},
				{At: "2026-12-01T05:11:00Z", Status: model.PlanRolledBack, Code: model.PlanCodeRolloutDone},
				{At: "2026-12-01T05:21:00Z", Status: model.PlanRolledBack, Code: code, Unmet: unmet},
			}}
	}
	for name, c := range map[string]struct {
		plan *model.ActionPlan
		want []string
	}{
		"恢复了":  {base(model.PlanAfterRollbackRecovered, model.PlanCodeRollbackRecovered), []string{"已改回原值，改回后恢复了", "改回后又盯了一段，恢复了"}},
		"还没恢复": {base(model.PlanAfterRollbackNotRecovered, model.PlanCodeRollbackNotRecovered, model.PlanCriterionResult{Metric: model.CriterionServiceP99, Service: "checkout", Value: 260, Actual: &slow, Outcome: model.PlanUnmetNotMet}), []string{"改回后还没恢复", "checkout 的 P99 延迟 900 毫秒"}},
		"没法判":  {base(model.PlanAfterRollbackUnjudged, model.PlanCodeTooFewRequests), []string{"改回后没法判断恢复没有：请求太少"}},
	} {
		got := buildPlans([]*model.ActionPlan{c.plan}, time.UTC)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s：要有「%s」：\n%s", name, w, got)
			}
		}
		if n := strings.Count(got, "没达标，已改回原值"); n != 2 { // 「现在」一次、经过里改回那一步一次
			t.Errorf("%s：改回只说一次，得 %d：\n%s", name, n, got)
		}
	}
}

// 事件时间线里同样各有各的话；没登记的原因照实说
func TestPlanTimelineText_AfterRollback(t *testing.T) {
	for kind, c := range map[string][2]string{
		aiops.TimelinePlanRollbackRecovered:    {model.PlanCodeRollbackRecovered, "恢复了"},
		aiops.TimelinePlanRollbackNotRecovered: {model.PlanCodeRollbackNotRecovered, "还没恢复"},
		aiops.TimelinePlanRollbackUnjudged:     {model.PlanCodeChangedElsewhere, "没法判断恢复没有：对象的设定又被改过"},
	} {
		got := planTimelineText(aiops.IncidentTimelineItem{Kind: kind, Plan: &aiops.IncidentTimelinePlan{Change: model.ChangeSetResources, Code: c[0]}})
		if !strings.Contains(got, c[1]) || strings.Contains(got, "失败") {
			t.Errorf("%s：%s", kind, got)
		}
	}
}
