package probededuct

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/slo"
)

func TestSubtractProbeResponses(t *testing.T) {
	items := []slo.IngressSLO{
		{ServiceKey: "shop.example.com", TotalRequests: 1000, TotalErrors: 10, StatusCodes: []slo.StatusCodeCount{{Code: "2xx", Count: 990}, {Code: "5xx", Count: 10}}},
		{ServiceKey: "api/api", TotalRequests: 200, StatusCodes: []slo.StatusCodeCount{{Code: "2xx", Count: 200}}},
		{ServiceKey: "multi/a", TotalRequests: 50},
		{ServiceKey: "multi/b", TotalRequests: 50},
		{ServiceKey: "quiet.example.com", TotalRequests: 120, StatusCodes: []slo.StatusCodeCount{{Code: "2xx", Count: 120}}},
		{ServiceKey: "elsewhere.example.com", TotalRequests: 4, StatusCodes: []slo.StatusCodeCount{{Code: "2xx", Count: 4}}},
	}
	counts := map[string]repository.ProbeResponses{
		"shop.example.com":      {Class2: 115, Class5: 5}, // 按域名统计的入口
		"api.example.com":       {Class2: 120},            // 按后端统计：经路由对上 api/api
		"multi.example.com":     {Class2: 120},            // 对上两个条目：不扣
		"quiet.example.com":     {Class2: 120},            // 只有探测在访问
		"elsewhere.example.com": {Class2: 2880},           // 这个入口只收到 4 个：扣到 0 为止
	}
	backends := map[string][]string{"api.example.com": {"api/api"}, "multi.example.com": {"multi/a", "multi/b"}}
	SubtractProbeResponses(items, counts, nil, backends, time.Hour)

	shop := items[0]
	if shop.TotalRequests != 880 || shop.TotalErrors != 5 || shop.StatusCodes[0].Count != 875 || shop.StatusCodes[1].Count != 5 {
		t.Errorf("域名入口：%+v", shop)
	}
	if shop.ErrorRate != 0.57 || shop.SuccessRate != 99.43 {
		t.Errorf("比率重算：%v %v", shop.ErrorRate, shop.SuccessRate)
	}
	if items[1].TotalRequests != 80 {
		t.Errorf("后端入口经路由对上：%+v", items[1])
	}
	if items[2].TotalRequests != 50 || items[3].TotalRequests != 50 {
		t.Error("对上两个条目时不扣")
	}
	if q := items[4]; q.TotalRequests != 0 || q.SuccessRate != 0 || q.RPS != 0 {
		t.Errorf("只有探测在访问的入口扣到 0：%+v", q)
	}
	if e := items[5]; e.TotalRequests != 0 || e.StatusCodes[0].Count != 0 {
		t.Errorf("入口收到的比探测少：扣到 0 为止：%+v", e)
	}
}

// 延迟分布扣探测：按桶扣（夹到 0），分位数按扣过的桶重算，平均延迟按探测耗时之和扣
func TestSubtractProbeResponses_Latency(t *testing.T) {
	items := []slo.IngressSLO{{
		ServiceKey: "shop.example.com", TotalRequests: 100, AvgMs: 40,
		StatusCodes: []slo.StatusCodeCount{{Code: "2xx", Count: 100}},
		LatencyBuckets: []slo.LatencyBucket{
			{LE: 10, Count: 60}, {LE: 50, Count: 20}, {LE: 100, Count: 15}, {LE: 100, Inf: true, Count: 5},
		},
	}}
	counts := map[string]repository.ProbeResponses{"shop.example.com": {Class2: 20}}
	// 探测 20 次：都落在 50~100 之间（客户端总耗时偏长），另有 3 次超出（多于入口那一桶，夹到 0 不出负数）
	durations := map[string]repository.ProbeDurations{"shop.example.com": {Bounds: []float64{10, 50, 100}, Buckets: []int64{0, 0, 17, 3}, Sum: 20 * 80}}
	SubtractProbeResponses(items, counts, durations, nil, time.Hour)
	it := items[0]
	got := []int64{it.LatencyBuckets[0].Count, it.LatencyBuckets[1].Count, it.LatencyBuckets[2].Count, it.LatencyBuckets[3].Count}
	if got[0] != 60 || got[1] != 20 || got[2] != 0 || got[3] != 2 {
		t.Errorf("按桶扣：%v", got)
	}
	if it.P95Ms <= 10 || it.P95Ms > 50 { // 没扣之前落在 50~100
		t.Errorf("分位数按扣过的桶重算：p95=%v", it.P95Ms)
	}
	if it.AvgMs != 30 { // (40×100 − 80×20) / 80
		t.Errorf("平均延迟：%v", it.AvgMs)
	}
}

// 几种入口同时在用，各自分的档不一样：每个条目按自己的档扣，边界是问了一次的全部边界里挑出来的
func TestSubtractProbeResponses_EachIngressHasItsOwnBuckets(t *testing.T) {
	coarse := []slo.LatencyBucket{{LE: 100, Count: 50}, {LE: 300, Count: 0}, {LE: 300, Inf: true}}
	fine := []slo.LatencyBucket{{LE: 5, Count: 30}, {LE: 50, Count: 20}, {LE: 50, Inf: true, Count: 10}}
	items := []slo.IngressSLO{
		{ServiceKey: "shop/web", TotalRequests: 50, LatencyBuckets: coarse},
		{ServiceKey: "shop/api", TotalRequests: 60, LatencyBuckets: fine},
	}
	bounds := LatencyBounds(items, nil)
	if !slices.Equal(bounds, []float64{5, 50, 100, 300}) {
		t.Fatalf("要问的边界：%v", bounds)
	}
	// 每个域名各探测 10 次：4 次在 5 毫秒以内，3 次 5~50，2 次 50~100，1 次超过 300
	each := repository.ProbeDurations{Bounds: bounds, Buckets: []int64{4, 3, 2, 0, 1}, Sum: 600}
	counts := map[string]repository.ProbeResponses{"www.example.com": {Class2: 10}, "api.example.com": {Class2: 10}}
	SubtractProbeResponses(items, counts, map[string]repository.ProbeDurations{"www.example.com": each, "api.example.com": each},
		map[string][]string{"www.example.com": {"shop/web"}, "api.example.com": {"shop/api"}}, time.Hour)
	if got := []int64{coarse[0].Count, coarse[1].Count, coarse[2].Count}; !slices.Equal(got, []int64{41, 0, 0}) {
		t.Errorf("粗的那一种：%v", got)
	}
	if got := []int64{fine[0].Count, fine[1].Count, fine[2].Count}; !slices.Equal(got, []int64{26, 17, 7}) {
		t.Errorf("细的那一种：%v", got)
	}
	// 个数一样、边界不一样：问过的边界里没有它的，不扣
	other := []slo.LatencyBucket{{LE: 7, Count: 9}, {LE: 70, Count: 9}, {LE: 700, Count: 9}, {LE: 7000, Count: 9}, {LE: 7000, Inf: true, Count: 9}}
	if subtractBuckets(other, each) || other[0].Count != 9 {
		t.Errorf("边界对不上时不该扣：%v", other)
	}
}

// 历史每一段同样扣：次数、错误率、每秒请求，延迟桶扣完重算 P95
func TestSubtractProbeHistory(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	items := []slo.IngressSLO{{ServiceKey: "shop.example.com"}}
	points := []slo.SLOHistoryPoint{{
		Timestamp: t0, ServiceKey: "shop.example.com", TotalRequests: 40, TotalErrors: 4, ErrorRate: 10, Availability: 90, RPS: 40.0 / 3600,
		P95Ms: 90, LatencyBuckets: []slo.LatencyBucket{{LE: 10, Count: 20}, {LE: 100, Count: 20}, {LE: 100, Inf: true}},
	}}
	slot := repository.ProbeSlot{Host: "shop.example.com", At: t0}
	points = SubtractProbeHistory(points, items,
		map[repository.ProbeSlot]repository.ProbeResponses{slot: {Class2: 18, Class5: 2}},
		map[repository.ProbeSlot]repository.ProbeDurations{slot: {Bounds: []float64{10, 100}, Buckets: []int64{0, 20, 0}}},
		nil, time.Hour)
	p := points[0]
	if p.TotalRequests != 20 || p.TotalErrors != 2 || p.ErrorRate != 10 || p.Availability != 90 || p.P95Ms > 10 {
		t.Errorf("这一段扣完：%+v", p)
	}
}

// 扣完一个请求都不剩的段去掉，不画成 0% 可用（收到的比探测少的段同样扣到 0、去掉）；没有探测的段原样留下
func TestSubtractProbeHistory_DropsEmptySlots(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Hour)
	t2 := t1.Add(time.Hour)
	points := []slo.SLOHistoryPoint{
		{Timestamp: t0, ServiceKey: "shop.example.com", TotalRequests: 5, Availability: 100},
		{Timestamp: t1, ServiceKey: "shop.example.com", TotalRequests: 3, Availability: 100},
		{Timestamp: t2, ServiceKey: "shop.example.com", TotalRequests: 3, Availability: 100},
	}
	counts := map[repository.ProbeSlot]repository.ProbeResponses{
		{Host: "shop.example.com", At: t0}: {Class2: 5},
		{Host: "shop.example.com", At: t1}: {Class2: 5},
	}
	got := SubtractProbeHistory(points, []slo.IngressSLO{{ServiceKey: "shop.example.com"}}, counts, nil, nil, time.Hour)
	if len(got) != 1 || !got[0].Timestamp.Equal(t2) || got[0].TotalRequests != 3 {
		t.Errorf("扣到 0 的段去掉、没有探测的段原样留下：%+v", got)
	}
}

// 历史的每一段按确切的 5xx 个数扣探测（不从四舍五入后的错误率反推），4xx 同样扣掉探测收到的 4xx
func TestSubtractProbeHistory_ExactCounts(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)
	items := []slo.IngressSLO{{ServiceKey: "shop.example.com"}}
	// 10 万个请求里 3 个 5xx：错误率四舍五入后是 0，反推会把这 3 个当成 0 个
	points := []slo.SLOHistoryPoint{{Timestamp: t0, ServiceKey: "shop.example.com", TotalRequests: 100000, TotalErrors: 3, ClientErrors: 50, ErrorRate: 0, Availability: 100}}
	slot := repository.ProbeSlot{Host: "shop.example.com", At: t0}
	got := SubtractProbeHistory(points, items, map[repository.ProbeSlot]repository.ProbeResponses{slot: {Class2: 10, Class4: 5, Class5: 1}}, nil, nil, 6*time.Hour)
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	p := got[0]
	if p.TotalRequests != 99984 || p.TotalErrors != 2 || p.ClientErrors != 45 {
		t.Errorf("扣完 请求 / 5xx / 4xx：%d / %d / %d，want 99984 / 2 / 45", p.TotalRequests, p.TotalErrors, p.ClientErrors)
	}
}
