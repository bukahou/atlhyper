package investigation

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 抓剖析的方案在调查 / 复盘上下文里：不说「观察期满，达标，改动保留」，说抓到了没有
func TestPlanTimelineText_Capture(t *testing.T) {
	plan := &aiops.IncidentTimelinePlan{ID: "p1", Change: model.ChangeCaptureProfile, Namespace: "shop", Name: "checkout"}
	cases := map[string]aiops.IncidentTimelineItem{
		"抓到了协程剖析（shop/checkout）":                 {Kind: aiops.TimelinePlanSucceeded, Plan: plan},
		"alice 批准抓一次协程剖析（shop/checkout）":         {Kind: aiops.TimelinePlanApproved, Actor: "alice", Plan: plan},
		"AtlHyper 按白名单自己抓了一次协程剖析（shop/checkout）": {Kind: aiops.TimelinePlanApproved, Actor: planActorSystem, Plan: plan},
	}
	for want, it := range cases {
		if got := planTimelineText(it); got != want {
			t.Errorf("%q，期望 %q", got, want)
		}
	}
	failed := *plan
	failed.Code = model.PlanCodeProfileUnreached
	if got := planTimelineText(aiops.IncidentTimelineItem{Kind: aiops.TimelinePlanFailed, Plan: &failed}); !strings.HasPrefix(got, "没抓到协程剖析（shop/checkout）：连不上") {
		t.Errorf("没抓到：%q", got)
	}
}
