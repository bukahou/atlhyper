package sloview

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// summarize 汇总：判得出的入口（目标窗口里有请求）才进平均、预算最紧、最慢；没有请求、没采到、数据还太少的分开数
func summarize(domains []model.DomainSLOResponseV2, otel *cluster.OTelSnapshot) model.SLOSummary {
	sum := model.SLOSummary{Total: len(domains), TotalDomains: len(domains)}
	if otel != nil {
		sum.TotalServices = len(otel.SLOIngress)
	}
	var availSum, budgetSum float64
	days := 0
	for i, d := range domains {
		if d.Target != nil {
			if i == 0 {
				days = d.Target.WindowDays
			} else if days != d.Target.WindowDays {
				days = -1
			}
		}
		switch d.Status {
		case statusHealthy:
			sum.HealthyCount++
			sum.Passing++
		case statusWarning:
			sum.WarningCount++
		case statusCritical:
			sum.CriticalCount++
		}
		if p := d.PartialData; p != nil && (sum.DataSpanSeconds == nil || p.SpanSeconds > *sum.DataSpanSeconds) {
			sum.DataSpanSeconds = &p.SpanSeconds
		}
		switch {
		case !d.TargetWindowCollected:
			sum.NotCollected++
			continue
		case d.TargetSummary != nil && d.PartialData != nil && !d.PartialData.Enough:
			sum.TooEarly++
			continue
		case d.TargetSummary == nil || d.ErrorBudgetRemaining == nil:
			sum.NoData++
			continue
		}
		sum.Judged++
		availSum += d.TargetSummary.Availability
		budgetSum += *d.ErrorBudgetRemaining
		sum.TotalRPS += d.TargetSummary.RequestsPerSec
		if sum.TightestBudget == nil || *d.ErrorBudgetRemaining < sum.TightestBudget.Value {
			sum.TightestBudget = &model.SLOHostValue{Host: d.Domain, Value: *d.ErrorBudgetRemaining}
		}
		if p95 := float64(d.TargetSummary.P95Latency); sum.Slowest == nil || p95 > sum.Slowest.Value {
			sum.Slowest = &model.SLOHostValue{Host: d.Domain, Value: p95}
		}
	}
	if days > 0 {
		sum.WindowDays = days
	}
	if sum.Judged > 0 {
		a, b := availSum/float64(sum.Judged), budgetSum/float64(sum.Judged)
		sum.AvgAvailability, sum.AvgErrorBudget = &a, &b
	}
	return sum
}
