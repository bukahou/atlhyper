package sloview

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

func TestWithBars(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 20, 0, 0, time.UTC)
	otel := &cluster.OTelSnapshot{SLOWindows: map[string]*slomodel.SLOWindowData{
		"7d": {History: []slomodel.SLOHistoryPoint{{Timestamp: now.Truncate(6 * time.Hour), ServiceKey: "k1", Availability: 99.9, TotalRequests: 100}}},
	}}
	domains := []model.DomainSLOResponseV2{{Domain: "a.example.com", Services: []model.ServiceSLO{{ServiceKey: "k1"}}, Target: &model.SLOTargetSpec{Availability: 99.5}}}
	withBars(domains, otel, now)
	d := domains[0]
	if len(d.Bars7d) != 28 || d.Bars7d[27].State != "ok" || d.Bars7d[0].State != "none" {
		t.Errorf("7 天 28 格，有请求的那格写好不好：%+v", d.Bars7d)
	}
	withBars(domains, &cluster.OTelSnapshot{}, now)
	for _, b := range domains[0].Bars7d {
		if b.State != "none" {
			t.Fatalf("没有历史时全是 none，不是 ok：%+v", domains[0].Bars7d)
		}
	}
}

// 汇总：判得出的（目标窗口里有请求）才进预算最紧与最慢；没有请求、没采到的分开数；目标窗口都一样时给天数
func TestSummarize(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	week := &model.SLOTargetSpec{Availability: 99, P95Latency: 300, WindowDays: 7}
	sum := summarize([]model.DomainSLOResponseV2{
		{Domain: "a.example.com", Target: week, TargetWindowCollected: true, Status: statusHealthy, ErrorBudgetRemaining: f(88), TargetSummary: &model.SLOMetrics{Availability: 100, P95Latency: 240}},
		{Domain: "b.example.com", Target: week, TargetWindowCollected: true, Status: statusWarning, ErrorBudgetRemaining: f(61), TargetSummary: &model.SLOMetrics{Availability: 99.5, P95Latency: 1800}},
		{Domain: "c.example.com", Target: week, TargetWindowCollected: true, Status: statusUnknown},
		{Domain: "d.example.com", Target: week, Status: statusUnknown},
	}, nil)
	if sum.Total != 4 || sum.Passing != 1 || sum.Judged != 2 || sum.NoData != 1 || sum.NotCollected != 1 || sum.WindowDays != 7 {
		t.Errorf("达标 / 判得出 / 一共 / 没请求 / 没采到 / 天数：%d / %d / %d / %d / %d / %d", sum.Passing, sum.Judged, sum.Total, sum.NoData, sum.NotCollected, sum.WindowDays)
	}
	if sum.TightestBudget == nil || sum.TightestBudget.Host != "b.example.com" || sum.Slowest == nil || sum.Slowest.Value != 1800 {
		t.Errorf("预算最紧与最慢：%+v %+v", sum.TightestBudget, sum.Slowest)
	}
	if sum.AvgErrorBudget == nil || *sum.AvgErrorBudget != 74.5 || sum.AvgAvailability == nil || *sum.AvgAvailability != 99.75 {
		t.Errorf("平均只算判得出的两个：%v %v", sum.AvgErrorBudget, sum.AvgAvailability)
	}
	mixed := summarize([]model.DomainSLOResponseV2{
		{Domain: "a.example.com", Target: week}, {Domain: "b.example.com", Target: &model.SLOTargetSpec{WindowDays: 3}},
	}, nil)
	if mixed.WindowDays != 0 {
		t.Errorf("目标窗口各不相同时天数为 0：%d", mixed.WindowDays)
	}
	empty := summarize(nil, nil)
	if empty.TightestBudget != nil || empty.Slowest != nil || empty.AvgErrorBudget != nil || empty.WindowDays != 0 {
		t.Error("没有入口时后两项与平均为 null、天数为 0")
	}
}
