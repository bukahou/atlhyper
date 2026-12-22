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

// 给模型的方案上下文带上缺项：待批准的写现在缺哪几项（自动执行因此没执行、人批准照常），批准过的写批准那一刻缺的；
// 都齐、没记（改版前批准的）不写
func TestBuildPlans_Gaps(t *testing.T) {
	proposed := confirmedPlan("")
	proposed.Status, proposed.Steps = model.PlanProposed, []model.PlanStep{{At: "2026-12-01T00:00:00Z", Status: model.PlanProposed, Actor: "atlhyper"}}
	proposed.Gaps = []model.PlanNeedGap{{Need: model.PlanNeedFreshData}, {Need: model.PlanNeedEvidence, Unverified: true}}
	got := buildPlans([]*model.ActionPlan{proposed}, time.UTC)
	if !strings.Contains(got, "自动执行要的几项现在缺：目标数据是新的、调查有依据（核对不了）") {
		t.Errorf("待批准的缺项：%s", got)
	}
	approved := confirmedPlan(model.PlanConfirmedByReceipt)
	approved.ApprovalGaps = []model.PlanNeedGap{{Need: model.PlanNeedSequencedAgent}}
	if got := buildPlans([]*model.ActionPlan{approved}, time.UTC); !strings.Contains(got, "批准时缺：集群的快照带序号") {
		t.Errorf("批准时缺的：%s", got)
	}
	ok := confirmedPlan("")
	ok.ApprovalGaps = []model.PlanNeedGap{}
	proposedOK := confirmedPlan("")
	proposedOK.Status, proposedOK.Gaps = model.PlanProposed, []model.PlanNeedGap{}
	if got := buildPlans([]*model.ActionPlan{ok, proposedOK, confirmedPlan("")}, time.UTC); strings.Contains(got, "缺") {
		t.Errorf("都齐、没记的不写：%s", got)
	}
}
