package slo

import (
	"testing"

	slomodel "AtlHyper/model_v3/slo"
)

// 这段时间没有请求的入口：各分布是空数组，不是 null（前端按数组读）
func TestLatencyDistributionOf_NoRequests(t *testing.T) {
	got := latencyDistributionOf("quiet.example.com", nil, map[string]bool{"quiet": true}, nil)
	if got.Buckets == nil || got.Methods == nil || got.StatusCodes == nil {
		t.Errorf("空数组而不是 null：%+v", got)
	}
	if got.TotalRequests != 0 || got.P95LatencyMs != 0 {
		t.Errorf("没有请求时各数为 0：%+v", got)
	}
}

func TestLatencyDistributionOf_Aggregates(t *testing.T) {
	ingress := []slomodel.IngressSLO{
		{ServiceKey: "a", TotalRequests: 100, P95Ms: 200, StatusCodes: []slomodel.StatusCodeCount{{Code: "2xx", Count: 90}, {Code: "5xx", Count: 10}},
			LatencyBuckets: []slomodel.LatencyBucket{{LE: 100, Count: 60}, {LE: 500, Count: 40}}},
		{ServiceKey: "b", TotalRequests: 100, P95Ms: 400, StatusCodes: []slomodel.StatusCodeCount{{Code: "2xx", Count: 100}}},
		{ServiceKey: "other", TotalRequests: 999, StatusCodes: []slomodel.StatusCodeCount{{Code: "4xx", Count: 999}}},
	}
	got := latencyDistributionOf("shop.example.com", ingress, map[string]bool{"a": true, "b": true}, nil)
	if got.TotalRequests != 200 || got.P95LatencyMs != 300 {
		t.Errorf("只合这个域名的服务、P95 按请求数加权：%+v", got)
	}
	ingress[1].LatencyBuckets = []slomodel.LatencyBucket{{LE: 100, Count: 100}, {LE: 500, Count: 0}}
	if got := latencyDistributionOf("shop.example.com", ingress, map[string]bool{"a": true, "b": true}, nil); got.P95LatencyMs != 400 {
		t.Errorf("两个服务都有桶：桶相加后取分位（160 个 ≤100ms、40 个在 100–500ms，第 190 个在 400），实际 %d", got.P95LatencyMs)
	}
	if len(got.StatusCodes) != 2 || got.StatusCodes[0].Code != "2xx" || got.StatusCodes[0].Count != 190 || got.StatusCodes[1].Code != "5xx" {
		t.Errorf("状态码按 code 升序合并：%+v", got.StatusCodes)
	}
	if len(got.Buckets) != 2 || got.Buckets[0].LE != 100 {
		t.Errorf("延迟桶按上界升序：%+v", got.Buckets)
	}
	if len(got.Backends) != 2 || got.Backends[0].Service != "a" || got.Backends[0].Errors5xx != 10 || got.Backends[0].SharePct != 100 ||
		got.Backends[1].Service != "b" || got.Backends[1].Errors5xx != 0 || got.Backends[1].SharePct != 0 {
		t.Errorf("按后端拆开 5xx、多的在前：%+v", got.Backends)
	}
}

// 后端的服务键拆成命名空间与服务名；没有请求的入口没有后端行（是空数组）
func TestLatencyDistributionOf_BackendKeys(t *testing.T) {
	ingress := []slomodel.IngressSLO{
		{ServiceKey: "shop/web", TotalRequests: 10, StatusCodes: []slomodel.StatusCodeCount{{Code: "5xx", Count: 1}}},
		{ServiceKey: "shop/api", TotalRequests: 30, StatusCodes: []slomodel.StatusCodeCount{{Code: "5xx", Count: 3}}},
	}
	got := latencyDistributionOf("x", ingress, map[string]bool{"shop/web": true, "shop/api": true}, nil)
	if len(got.Backends) != 2 || got.Backends[0].Namespace != "shop" || got.Backends[0].Service != "api" || got.Backends[0].SharePct != 75 {
		t.Errorf("按服务键拆、占比一位小数：%+v", got.Backends)
	}
	if quiet := latencyDistributionOf("q", nil, map[string]bool{}, nil); quiet.Backends == nil || len(quiet.Backends) != 0 {
		t.Errorf("没有请求时是空数组：%+v", quiet.Backends)
	}
}

// 超出的那一桶排在最后、标 inf；旧版 Agent 写成 LE 0 的也认成超出
func TestLatencyDistributionOf_OverflowLast(t *testing.T) {
	ingress := []slomodel.IngressSLO{
		{ServiceKey: "a", TotalRequests: 10, LatencyBuckets: []slomodel.LatencyBucket{{LE: 100, Count: 6}, {LE: 500, Count: 2}, {LE: 500, Inf: true, Count: 1}}},
		{ServiceKey: "b", TotalRequests: 10, LatencyBuckets: []slomodel.LatencyBucket{{LE: 100, Count: 8}, {LE: 0, Count: 2}}},
	}
	got := latencyDistributionOf("x", ingress, map[string]bool{"a": true, "b": true}, nil)
	n := len(got.Buckets)
	if n != 3 || !got.Buckets[n-1].Inf || got.Buckets[n-1].Count != 3 || got.Buckets[n-1].LE != 500 || got.Buckets[0].LE != 100 || got.Buckets[0].Count != 14 {
		t.Errorf("%+v", got.Buckets)
	}
}

// 「5xx 来自哪个后端」的链接指向服务页认的名字：路由写的 K8s Service 名与链路名不同时是链路名
func TestLatencyDistributionOf_BackendPage(t *testing.T) {
	ingress := []slomodel.IngressSLO{
		{ServiceKey: "shop/gateway", TotalRequests: 10, StatusCodes: []slomodel.StatusCodeCount{{Code: "5xx", Count: 1}}},
		{ServiceKey: "shop/web", TotalRequests: 5},
	}
	page := func(ref string) string {
		if ref == "shop/gateway" {
			return "shop/gateway-dev"
		}
		return ref
	}
	got := latencyDistributionOf("x", ingress, map[string]bool{"shop/gateway": true, "shop/web": true}, page)
	if len(got.Backends) != 2 || got.Backends[0].Service != "gateway" || got.Backends[0].PageService != "gateway-dev" || got.Backends[1].PageService != "web" {
		t.Errorf("服务页的名字：%+v", got.Backends)
	}
}

// 加权 P95 不拿 P90 顶替（P95 为 0 就是这一份没有请求的分位）
func TestLatencyDistributionOf_P95NotReplacedByP90(t *testing.T) {
	ingress := []slomodel.IngressSLO{
		{ServiceKey: "a", TotalRequests: 100, P95Ms: 200},
		{ServiceKey: "b", TotalRequests: 100, P95Ms: 0, P90Ms: 600},
	}
	if got := latencyDistributionOf("shop.example.com", ingress, map[string]bool{"a": true, "b": true}, nil); got.P95LatencyMs != 100 {
		t.Errorf("P95 = %d，want 100（b 的 P95 是 0，不用它的 P90 600 顶替）", got.P95LatencyMs)
	}
}
