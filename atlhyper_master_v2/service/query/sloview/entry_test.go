package sloview

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	slomodel "AtlHyper/model_v3/slo"
)

// 依赖图入口节点的「现在」：最近 5 分钟这个域名各后端的请求合起来，错误率与 P95 对这个域名的 SLO 目标
func TestEntryJudge_Status(t *testing.T) {
	recent := []slomodel.IngressSLO{
		{ServiceKey: "shop/gateway", TotalRequests: 1000, TotalErrors: 50, P95Ms: 100}, // 错误率 5%
		{ServiceKey: "shop/slow", TotalRequests: 1000, TotalErrors: 0, P95Ms: 400},     // P95 400 毫秒
		{ServiceKey: "shop/fine", TotalRequests: 1000, TotalErrors: 2, P95Ms: 120},     // 错误率 0.2%
		{ServiceKey: "shop/fine-b", TotalRequests: 1000, TotalErrors: 2, P95Ms: 150},   // 同一个域名的第二个后端
		{ServiceKey: "shop/idle", TotalRequests: 0, TotalErrors: 0, P95Ms: 0},          // 这 5 分钟没有请求
		{ServiceKey: "shop/strict", TotalRequests: 1000, TotalErrors: 0, P95Ms: 250},   // 默认目标下达标，配了 200 毫秒就超
	}
	targets := []model.SLOTargetResponse{
		{Host: "strict.example.com", AvailabilityTarget: 99, P95LatencyTarget: 200, WindowDays: 7},
	}
	j := NewEntryJudge(recent, targets)
	cases := []struct {
		host     string
		backends []string
		want     string
	}{
		{"errors.example.com", []string{"shop/gateway"}, statusCritical},
		{"slow.example.com", []string{"shop/slow"}, statusWarning},
		{"fine.example.com", []string{"shop/fine", "shop/fine-b", "shop/fine"}, statusHealthy},
		{"idle.example.com", []string{"shop/idle"}, statusUnknown},
		{"ghost.example.com", []string{"shop/not-in-slo"}, statusUnknown},
		{"strict.example.com", []string{"shop/strict"}, statusWarning},  // 按配过的目标判
		{"default.example.com", []string{"shop/strict"}, statusHealthy}, // 没配过的按默认目标（与 SLO 页同一套取法）
	}
	for _, c := range cases {
		if got := j.Status(c.host, c.backends); got != c.want {
			t.Errorf("%s %v → %q，want %q", c.host, c.backends, got, c.want)
		}
	}
	var none *EntryJudge
	if got := none.Status("errors.example.com", []string{"shop/gateway"}); got != statusUnknown {
		t.Errorf("目标没读到（judge 为 nil）时一律未知：%q", got)
	}
}

// 一个域名几个后端合起来的数：请求、错误相加；与 SLO 页域名汇总同一个函数
func TestMergeIngress(t *testing.T) {
	if mergeIngress(nil) != nil || mergeIngress([]slomodel.IngressSLO{{ServiceKey: "a"}}) != nil {
		t.Error("没有请求时为 nil")
	}
	m := mergeIngress([]slomodel.IngressSLO{
		{ServiceKey: "a", TotalRequests: 300, TotalErrors: 3, RPS: 1, P95Ms: 100, P99Ms: 200},
		{ServiceKey: "b", TotalRequests: 100, TotalErrors: 1, RPS: 0.5, P95Ms: 300, P99Ms: 400},
	})
	if m == nil || m.TotalRequests != 400 || m.BadRequests != 4 || m.GoodRequests != 396 || m.ErrorRate != 1 || m.P95Latency != 150 || m.RequestsPerSec != 1.5 {
		t.Errorf("%+v", m)
	}
}
