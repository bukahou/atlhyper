package investigation

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 给模型的方案经过写清是哪个服务没达标、读到多少；没法判的写原因；没记的不加
func TestBuildPlans_NamesUnmetService(t *testing.T) {
	slow, few := 2000.0, 90.0
	plan := &model.ActionPlan{Title: "调大内存", Status: model.PlanRolledBack, Change: model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "web"}},
		Steps: []model.PlanStep{
			{At: "2026-12-01T05:00:00Z", Status: model.PlanWatching},
			{At: "2026-12-01T05:10:00Z", Status: model.PlanRollingBack, Code: model.PlanCodeCriteriaNotMet, Unmet: []model.PlanCriterionResult{
				{Metric: model.CriterionServiceP99, Service: "checkout", Op: "lte", Value: 260, Actual: &slow, Samples: 500, Outcome: model.PlanUnmetNotMet},
				{Metric: model.CriterionServiceP99, Service: "payment", Op: "lte", Value: 260, Actual: &few, Samples: 5, Outcome: model.PlanUnmetTooFew},
				{Metric: model.CriterionServiceErrorRate, Service: "cart", Op: "lte", Value: 0.016, Outcome: model.PlanUnmetNoData},
			}},
			{At: "2026-12-01T05:10:05Z", Status: model.PlanRolledBack},
		}}
	got := buildPlans([]*model.ActionPlan{plan}, time.UTC)
	for _, want := range []string{"checkout 的 P99 延迟 2000 毫秒（要 ≤ 260）", "payment 的 P99 延迟没法判（判定窗口里只有 5 个请求）", "cart 的错误率读不到"} {
		if !strings.Contains(got, want) {
			t.Errorf("要有「%s」：\n%s", want, got)
		}
	}
	if n := strings.Count(got, "没算达标的"); n != 1 {
		t.Errorf("只在下结论的那一步写一次，得 %d 次：\n%s", n, got)
	}
}
