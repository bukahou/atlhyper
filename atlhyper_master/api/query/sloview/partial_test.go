package sloview

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

const partialKey = "shop/checkout"

// spanOTel 7 天那一档：入口指标从 span 之前开始有样本，这个后端 total 个请求、bad 个 5xx；platform 是整个平台最早的数据离现在多久（0 = 查不到）
func spanOTel(span, platform time.Duration, total, bad int64) *cluster.OTelSnapshot {
	end := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	first := end.Add(-span)
	out := &cluster.OTelSnapshot{SLOWindows: map[string]*slomodel.SLOWindowData{"7d": {
		Current:  []slomodel.IngressSLO{{ServiceKey: partialKey, TotalRequests: total, TotalErrors: bad, SuccessRate: 100 * float64(total-bad) / float64(max(total, 1))}},
		Coverage: &slomodel.SLOWindowCoverage{IdleBackends: []string{}, FirstAt: &first, LastAt: &end},
	}}}
	if platform > 0 {
		out.Freshness = &cluster.SignalFreshness{EarliestAt: end.Add(-platform)}
	}
	return out
}

func assessSpan(otel *cluster.OTelSnapshot) model.DomainSLOResponseV2 {
	target := &model.SLOTargetSpec{Availability: 99.9, P95Latency: 300, WindowDays: 7}
	return assessDomain("shop.example.com", true, []model.ServiceSLO{{ServiceKey: partialKey}}, target, otel, newTargetWindows(otel))
}

const day = 24 * time.Hour

// 数据不满目标窗口：写明只有多久的；太少（不到 1 小时，或一次失败就能定成没达标）时不下结论；够了照判
func TestAssess_PartialData(t *testing.T) {
	for _, c := range []struct {
		name       string
		otel       *cluster.OTelSnapshot
		status     string
		partial    time.Duration // 0 = 不提
		enough     bool
		wantBudget bool
	}{
		{"刚装 10 分钟、几十个请求里一个 5xx", spanOTel(10*time.Minute, 10*time.Minute, 60, 1), statusUnknown, 10 * time.Minute, false, false},
		{"刚装 10 分钟、全都打得开", spanOTel(10*time.Minute, 10*time.Minute, 60, 0), statusUnknown, 10 * time.Minute, false, false},
		{"5 小时、一次失败", spanOTel(5*time.Hour, 5*time.Hour, 200, 1), statusUnknown, 5 * time.Hour, false, false},
		{"5 小时、一直在错", spanOTel(5*time.Hour, 5*time.Hour, 200, 40), statusCritical, 5 * time.Hour, true, true},
		{"5 小时、没有错", spanOTel(5*time.Hour, 5*time.Hour, 200, 0), statusHealthy, 5 * time.Hour, true, true},
		{"保留期只有 3 天", spanOTel(3*day, 3*day, 50000, 0), statusHealthy, 3 * day, true, true},
		{"满 7 天、一次失败：照旧", spanOTel(7*day-time.Minute, 7*day, 200, 1), statusCritical, 0, false, true},
		{"入口指标在窗口开头断过，平台的数据够久：照旧", spanOTel(6*day, 8*day, 200, 1), statusCritical, 0, false, true},
	} {
		d := assessSpan(c.otel)
		if d.Status != c.status || d.Services[0].Status != c.status || (d.ErrorBudgetRemaining != nil) != c.wantBudget || (d.Budget != nil) != c.wantBudget || d.TargetSummary == nil {
			t.Errorf("%s：状态 %s / %s，预算 %v %v", c.name, d.Status, d.Services[0].Status, d.ErrorBudgetRemaining, d.Budget)
		}
		if (d.PartialData != nil) != (c.partial > 0) || (d.PartialData != nil && (d.PartialData.SpanSeconds != int64(c.partial/time.Second) || d.PartialData.Enough != c.enough)) {
			t.Errorf("%s：%+v", c.name, d.PartialData)
		}
	}
	// 旧版 Agent 不带样本起止：不知道有多久，照旧判
	old := spanOTel(10*time.Minute, 10*time.Minute, 60, 1)
	old.SLOWindows["7d"].Coverage = nil
	if d := assessSpan(old); d.Status != statusCritical || d.PartialData != nil {
		t.Errorf("旧版 Agent：%s %+v", d.Status, d.PartialData)
	}
}

// 汇总：数据还太少的入口单独数，不进达标、没达标、平均与预算最紧
func TestSummarize_TooEarly(t *testing.T) {
	early, ok := assessSpan(spanOTel(10*time.Minute, 0, 60, 1)), assessSpan(spanOTel(5*time.Hour, 0, 200, 0))
	sum := summarize([]model.DomainSLOResponseV2{early, ok}, nil)
	if sum.TooEarly != 1 || sum.Judged != 1 || sum.Passing != 1 || sum.CriticalCount != 0 || sum.NoData != 0 || sum.TightestBudget == nil || sum.TightestBudget.Value <= 0 {
		t.Errorf("%+v", sum)
	}
	if sum.DataSpanSeconds == nil || *sum.DataSpanSeconds != int64(5*time.Hour/time.Second) {
		t.Errorf("一共有多久的数据：%v", sum.DataSpanSeconds)
	}
	if full := summarize([]model.DomainSLOResponseV2{assessSpan(spanOTel(7*day, 7*day, 200, 0))}, nil); full.DataSpanSeconds != nil || full.TooEarly != 0 {
		t.Errorf("够长时不提：%+v", full)
	}
}
