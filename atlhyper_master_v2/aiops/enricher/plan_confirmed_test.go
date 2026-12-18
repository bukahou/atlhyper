package enricher

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
)

func confirmedPlan(by string) *model.ActionPlan {
	return &model.ActionPlan{ID: "plan-1", Title: "调大内存", Status: model.PlanSucceeded, ConfirmedBy: by,
		Change: model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "checkout"},
			Container: "app", Limits: map[string]string{"memory": "1Gi"}},
		Steps: []model.PlanStep{{At: "2026-12-01T00:11:00Z", Status: model.PlanSucceeded, Actor: "atlhyper", Code: model.PlanCodeCriteriaMet}},
	}
}

// 给模型的方案上下文写出改动生效靠什么确认的：有回执 / 只凭现值（可能是别处改成了同样的值）；没记的不写
func TestBuildPlans_ConfirmedBy(t *testing.T) {
	if got := buildPlans([]*model.ActionPlan{confirmedPlan(model.PlanConfirmedByReceipt)}, time.UTC); !strings.Contains(got, "改动生效：Agent 回报执行成功") {
		t.Errorf("有回执：%s", got)
	}
	if got := buildPlans([]*model.ActionPlan{confirmedPlan(model.PlanConfirmedByCurrentValue)}, time.UTC); !strings.Contains(got, "改动生效：没有执行回执，只凭对象现值是方案设的值") {
		t.Errorf("只凭现值：%s", got)
	}
	if got := buildPlans([]*model.ActionPlan{confirmedPlan("")}, time.UTC); strings.Contains(got, "改动生效") {
		t.Errorf("没记的不写：%s", got)
	}
}
