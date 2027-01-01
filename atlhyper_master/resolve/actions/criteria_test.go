package actions

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// 判定函数：只增不减的指标随时可判没达标；其余期满才判；服务指标样本不够 → 数据不够；读不到 → 期满前等、期满后没数据
func TestJudgeCriterion(t *testing.T) {
	oom := model.PlanCriterion{Metric: model.CriterionOOMKills, Op: "eq", Value: 0}
	restarts := model.PlanCriterion{Metric: model.CriterionRestarts, Op: "lte", Value: 0}
	available := model.PlanCriterion{Metric: model.CriterionAvailable, Op: "gte", Value: 1}
	p99 := model.PlanCriterion{Metric: model.CriterionServiceP99, Op: "lte", Value: 320, MinSamples: 30}
	errRate := model.PlanCriterion{Metric: model.CriterionServiceErrorRate, Op: "lte", Value: 0.02, MinSamples: 30}
	known := func(v float64) Reading { return Reading{Value: v, Known: true, Samples: -1} }
	sampled := func(v float64, n int64) Reading { return Reading{Value: v, Known: true, Samples: n} }
	cases := []struct {
		name string
		c    model.PlanCriterion
		r    Reading
		due  bool
		want Outcome
	}{
		{"OOM 随时判", oom, known(1), false, OutcomeNotMet},
		{"OOM 没有", oom, known(0), false, OutcomePending},
		{"OOM 期满", oom, known(0), true, OutcomeMet},
		{"重启随时判", restarts, known(2), false, OutcomeNotMet},
		{"可用副本没到期不判", available, known(0.5), false, OutcomePending},
		{"可用副本期满", available, known(1), true, OutcomeMet},
		{"可用副本期满没满", available, known(0.5), true, OutcomeNotMet},
		{"P99 没到期", p99, sampled(900, 500), false, OutcomePending},
		{"P99 期满回到范围", p99, sampled(280, 500), true, OutcomeMet},
		{"P99 期满没回到", p99, sampled(450, 500), true, OutcomeNotMet},
		{"样本不够", p99, sampled(100, 12), true, OutcomeTooFew},
		{"错误率回到范围", errRate, sampled(0.01, 40), true, OutcomeMet},
		{"读不到", errRate, Reading{}, true, OutcomeNoData},
		{"读不到没到期", errRate, Reading{}, false, OutcomePending},
		{"OOM 读不到期满", oom, Reading{}, true, OutcomeNoData},
		{"未知指标", model.PlanCriterion{Metric: "foo", Op: "eq"}, known(0), true, OutcomeNotMet},
	}
	for _, c := range cases {
		if got := JudgeCriterion(c.c, c.r, c.due); got != c.want {
			t.Errorf("%s：%v，要 %v", c.name, got, c.want)
		}
	}
}

// 方案整体：任一没达标 → 没达标；有读不到 → 没数据；只有样本不够 → 数据不够；全部达标 → 达标；有还在等的 → 等
func TestCombineOutcomes(t *testing.T) {
	for name, c := range map[string]struct {
		in   []Outcome
		want Outcome
	}{
		"全部达标":     {[]Outcome{OutcomeMet, OutcomeMet}, OutcomeMet},
		"有没达标":     {[]Outcome{OutcomeMet, OutcomeTooFew, OutcomeNotMet}, OutcomeNotMet},
		"有读不到":     {[]Outcome{OutcomeMet, OutcomeNoData, OutcomeTooFew}, OutcomeNoData},
		"只有样本不够":   {[]Outcome{OutcomeMet, OutcomeTooFew}, OutcomeTooFew},
		"还在等":      {[]Outcome{OutcomeMet, OutcomePending}, OutcomePending},
		"等的时候先没达标": {[]Outcome{OutcomePending, OutcomeNotMet}, OutcomeNotMet},
	} {
		if got := combineOutcomes(c.in); got != c.want {
			t.Errorf("%s：%v，要 %v", name, got, c.want)
		}
	}
}
