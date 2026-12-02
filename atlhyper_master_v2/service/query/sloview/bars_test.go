package sloview

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

func TestWithBars(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 20, 0, 0, time.UTC)
	otel := &cluster.OTelSnapshot{SLOWindows: map[string]*slomodel.SLOWindowData{
		"24h": {History: []slomodel.SLOHistoryPoint{{Timestamp: now.Truncate(time.Hour), ServiceKey: "k1", Availability: 99.9, TotalRequests: 100}}},
	}}
	domains := []model.DomainSLOResponseV2{{Domain: "a.example.com", Services: []model.ServiceSLO{{ServiceKey: "k1"}}, Target: &model.SLOTargetSpec{Availability: 99.5}}}
	withBars(domains, otel, now)
	d := domains[0]
	if len(d.Bars24h) != 24 || d.Bars24h[23].State != "ok" || d.Bars24h[0].State != "none" {
		t.Errorf("24 小时：%+v", d.Bars24h)
	}
	if len(d.Bars7d) != 28 {
		t.Fatalf("7 天 28 格：%d", len(d.Bars7d))
	}
	for _, b := range d.Bars7d {
		if b.State != "none" {
			t.Fatalf("没有 7d 历史时全是 none，不是 ok：%+v", d.Bars7d)
		}
	}
}

func TestWithSummaryExtras(t *testing.T) {
	var sum model.SLOSummary
	withSummaryExtras(&sum, []model.DomainSLOResponseV2{
		{Domain: "a.example.com", Status: statusHealthy, ErrorBudgetRemaining: 88, Summary: &model.SLOMetrics{P95Latency: 240}},
		{Domain: "b.example.com", Status: statusWarning, ErrorBudgetRemaining: 61, Summary: &model.SLOMetrics{P95Latency: 1800}},
		{Domain: "c.example.com", Status: statusUnknown},
	})
	if sum.Total != 3 || sum.Passing != 1 || sum.NoData != 1 {
		t.Errorf("达标几个 / 一共几个 / 没请求的：%d / %d / %d", sum.Passing, sum.Total, sum.NoData)
	}
	if sum.TightestBudget == nil || sum.TightestBudget.Host != "b.example.com" || sum.Slowest == nil || sum.Slowest.Value != 1800 {
		t.Errorf("预算最紧与最慢：%+v %+v", sum.TightestBudget, sum.Slowest)
	}
	var empty model.SLOSummary
	withSummaryExtras(&empty, nil)
	if empty.TightestBudget != nil || empty.Slowest != nil {
		t.Error("没有入口时后两项为 null")
	}
}
