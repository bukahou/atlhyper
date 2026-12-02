package sloview

import (
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/slo"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// withBars 给每个入口填上状态条：24 小时（每小时一格，取快照的 24h 窗口历史）与 7 天（每 6 小时一格，取 7d 窗口）。
// 某个窗口没有历史时那一条全是 none（还没采到），不是 ok
func withBars(domains []model.DomainSLOResponseV2, otel *cluster.OTelSnapshot, now time.Time) {
	var h24, h7 = historyOf(otel, "24h"), historyOf(otel, "7d")
	for i := range domains {
		d := &domains[i]
		keys := map[string]bool{}
		for _, s := range d.Services {
			keys[s.ServiceKey] = true
		}
		target := defaultTarget().Availability
		if d.Target != nil {
			target = d.Target.Availability
		}
		d.Bars24h = slo.DomainBars(h24, keys, target, now, time.Hour, 24)
		d.Bars7d = slo.DomainBars(h7, keys, target, now, 6*time.Hour, 28)
	}
}

func historyOf(otel *cluster.OTelSnapshot, window string) []slomodel.SLOHistoryPoint {
	if otel == nil || otel.SLOWindows == nil || otel.SLOWindows[window] == nil {
		return nil
	}
	return otel.SLOWindows[window].History
}

// withSummaryExtras 新界面的四个数：达标几个、一共几个、预算最紧的入口、P95 最慢的入口
func withSummaryExtras(sum *model.SLOSummary, domains []model.DomainSLOResponseV2) {
	sum.Total = len(domains)
	for _, d := range domains {
		switch d.Status {
		case statusHealthy:
			sum.Passing++
		case statusUnknown:
			sum.NoData++
		}
		if d.Summary == nil {
			continue
		}
		if sum.TightestBudget == nil || d.ErrorBudgetRemaining < sum.TightestBudget.Value {
			sum.TightestBudget = &model.SLOHostValue{Host: d.Domain, Value: d.ErrorBudgetRemaining}
		}
		if p95 := float64(d.Summary.P95Latency); sum.Slowest == nil || p95 > sum.Slowest.Value {
			sum.Slowest = &model.SLOHostValue{Host: d.Domain, Value: p95}
		}
	}
}
