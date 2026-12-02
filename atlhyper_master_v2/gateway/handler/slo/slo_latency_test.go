package slo

import (
	"testing"

	slomodel "AtlHyper/model_v3/slo"
)

// 这段时间没有请求的入口：各分布是空数组，不是 null（前端按数组读）
func TestLatencyDistributionOf_NoRequests(t *testing.T) {
	got := latencyDistributionOf("quiet.example.com", nil, map[string]bool{"quiet": true})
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
	got := latencyDistributionOf("shop.example.com", ingress, map[string]bool{"a": true, "b": true})
	if got.TotalRequests != 200 || got.P95LatencyMs != 300 {
		t.Errorf("只合这个域名的服务、P95 按请求数加权：%+v", got)
	}
	if len(got.StatusCodes) != 2 || got.StatusCodes[0].Code != "2xx" || got.StatusCodes[0].Count != 190 || got.StatusCodes[1].Code != "5xx" {
		t.Errorf("状态码按 code 升序合并：%+v", got.StatusCodes)
	}
	if len(got.Buckets) != 2 || got.Buckets[0].LE != 100 {
		t.Errorf("延迟桶按上界升序：%+v", got.Buckets)
	}
}

// 超出的那一桶排在最后、标 inf；旧版 Agent 写成 LE 0 的也认成超出
func TestLatencyDistributionOf_OverflowLast(t *testing.T) {
	ingress := []slomodel.IngressSLO{
		{ServiceKey: "a", TotalRequests: 10, LatencyBuckets: []slomodel.LatencyBucket{{LE: 100, Count: 6}, {LE: 500, Count: 2}, {LE: 500, Inf: true, Count: 1}}},
		{ServiceKey: "b", TotalRequests: 10, LatencyBuckets: []slomodel.LatencyBucket{{LE: 100, Count: 8}, {LE: 0, Count: 2}}},
	}
	got := latencyDistributionOf("x", ingress, map[string]bool{"a": true, "b": true})
	n := len(got.Buckets)
	if n != 3 || !got.Buckets[n-1].Inf || got.Buckets[n-1].Count != 3 || got.Buckets[n-1].LE != 500 || got.Buckets[0].LE != 100 || got.Buckets[0].Count != 14 {
		t.Errorf("%+v", got.Buckets)
	}
}
