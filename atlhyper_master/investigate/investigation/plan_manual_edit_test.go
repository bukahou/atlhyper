package investigation

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// 批准了也不会执行的方案：给模型的材料写明要人去哪里改，不说「人批准照常执行」；批准了就会执行的照旧
func TestBuildPlans_ManualEdit(t *testing.T) {
	plan := func(edit string) string {
		return buildPlans([]*model.ActionPlan{{
			Title: "调大内存", Status: model.PlanProposed, ManualEdit: edit, Gaps: []model.PlanNeedGap{{Need: model.PlanNeedOwnerKnown}},
			Change: model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "checkout"}, Container: "app", Limits: map[string]string{"memory": "1Gi"}},
		}}, nil)
	}
	for edit, want := range map[string]string{model.PlanEditGit: "要人去 git 里改", model.PlanEditHPA: "要人去改 HPA"} {
		if got := plan(edit); !strings.Contains(got, "批准了也不会执行") || !strings.Contains(got, want) || strings.Contains(got, "人批准照常执行") {
			t.Errorf("%s：\n%s", edit, got)
		}
	}
	if got := plan(""); strings.Contains(got, "批准了也不会执行") || !strings.Contains(got, "人批准照常执行") {
		t.Errorf("批准了就会执行的：\n%s", got)
	}
}
