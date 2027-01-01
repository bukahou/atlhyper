package sloview

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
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

// 耗时只分很少几档的入口：P95 是估的，不拿它说慢；分档本身就能证明超了目标的照说
func TestCoarseLatency_NotJudgedByEstimate(t *testing.T) {
	coarse := func(counts ...int64) slomodel.IngressSLO {
		it := slomodel.IngressSLO{ServiceKey: "shop/web", LatencyCoarse: true}
		var bounds []float64
		var each []uint64
		for i, le := range []float64{100, 300, 1200, 5000} {
			it.LatencyBuckets = append(it.LatencyBuckets, slomodel.LatencyBucket{LE: le, Count: counts[i]})
			it.TotalRequests += counts[i]
			bounds, each = append(bounds, le), append(each, uint64(counts[i]))
		}
		it.P95Ms = slomodel.HistogramPercentile(bounds, append(each, 0), 0.95)
		return it
	}
	const target = 200
	for name, tc := range map[string]struct {
		item      slomodel.IngressSLO
		status    string
		estimated bool
	}{
		"估出来 290，落在 100–300 这一档：不知道超没超": {coarse(10, 990, 0, 0), statusHealthy, true},
		"落在 300–1200 这一档：至少 300，超了":     {coarse(10, 10, 980, 0), statusWarning, true},
		"都在 100 以内": {coarse(1000, 0, 0, 0), statusHealthy, true},
		"分得够细的照读数判": {slomodel.IngressSLO{ServiceKey: "shop/web", TotalRequests: 1000, P95Ms: 290}, statusWarning, false},
	} {
		if tc.estimated && tc.item.P95Ms <= 0 {
			t.Fatalf("%s：没有估出 P95", name)
		}
		judge := NewEntryJudge([]slomodel.IngressSLO{tc.item}, []model.SLOTargetResponse{{Host: "shop.example.com", AvailabilityTarget: 99, P95LatencyTarget: target, WindowDays: 7}})
		if got := judge.Status("shop.example.com", []string{"shop/web"}); got != tc.status {
			t.Errorf("%s：%s，要 %s", name, got, tc.status)
		}
		for what, m := range map[string]*model.SLOMetrics{"一个后端": ingressToSLOMetrics(tc.item), "合起来": mergeIngress([]slomodel.IngressSLO{tc.item})} {
			if m.P95Estimated != tc.estimated {
				t.Errorf("%s，%s：估的 = %v", name, what, m.P95Estimated)
			}
		}
	}
	// 两种入口的分档混在一起：证明不了，也不说慢
	fine := slomodel.IngressSLO{ServiceKey: "shop/api", TotalRequests: 10, LatencyBuckets: []slomodel.LatencyBucket{{LE: 50, Count: 10}}}
	if m := mergeIngress([]slomodel.IngressSLO{coarse(0, 0, 1000, 0), fine}); !m.P95Estimated || m.JudgedP95() != 0 {
		t.Errorf("混着的：%+v", m)
	}
}
