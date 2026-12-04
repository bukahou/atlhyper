package query

import (
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/slo"
)

// SubtractProbeResponses 入口统计里扣掉 AtlHyper 自己的外部探测。
//
// 探测从外面进来、经过同一个入口，会被入口算进请求数（5xx 还算进错误）：不扣的话，没人访问的入口
// 也有了「请求」，可用性被自己的探测撑着。只扣收到回应的那些（连不上的没到入口）。
//
// 延迟分布同样要扣：入口桶里分不出哪几个是探测，按每次探测自己量到的总耗时放进对应的桶再扣，
// 扣完重算分位数。探测量的是客户端总耗时（含 DNS / 建连 / TLS），比入口记的服务端耗时长，
// 所以会扣在偏慢的桶上（误差方向已知）。durations 为 nil 时只扣次数。
//
// 域名对上入口条目：入口按域名统计时条目的 ServiceKey 就是域名；按后端统计时是路由里这个域名的后端。
// 一个域名对上不止一个条目（按路径分给几个后端）时，不知道探测落在哪一个，不扣 —— 宁可少扣，不扣错。
//
// 入口收到的请求比探测次数还少时不扣：探测没（全）经过这个入口（域名解析到别处的入口，或别的 Agent 也在探测），
// 照扣会把真实流量一起扣成 0。
func SubtractProbeResponses(items []slo.IngressSLO, counts map[string]repository.ProbeResponses, durations map[string]repository.ProbeDurations, hostBackends map[string][]string, window time.Duration) {
	for host, c := range counts {
		if c.Total() == 0 {
			continue
		}
		if match := matchProbeHost(items, host, hostBackends); match >= 0 && probesPassed(items[match].TotalRequests, c) {
			subtractOne(&items[match], c, window)
			if d, ok := durations[host]; ok {
				subtractLatency(&items[match], d)
			}
		}
	}
}

// probesPassed 入口收到的请求够不够装下这些探测（不够 = 探测没全经过这个入口，不扣）
func probesPassed(ingressRequests int64, c repository.ProbeResponses) bool {
	return ingressRequests >= c.Total()
}

// matchProbeHost 域名对上的那一个入口条目；对不上或不止一个时为 -1
func matchProbeHost(items []slo.IngressSLO, host string, hostBackends map[string][]string) int {
	match := -1
	for i := range items {
		key := items[i].ServiceKey
		if key == host || slices.Contains(hostBackends[host], key) {
			if match >= 0 {
				return -1 // 不止一个
			}
			match = i
		}
	}
	return match
}

// LatencyBounds 入口延迟桶的边界（不含超出的那一桶）；条目之间边界不一致时取第一个有桶的条目的
func LatencyBounds(items []slo.IngressSLO) []float64 {
	for _, it := range items {
		if b := bucketBounds(it.LatencyBuckets); len(b) > 0 {
			return b
		}
	}
	return nil
}

func bucketBounds(buckets []slo.LatencyBucket) []float64 {
	var out []float64
	for _, b := range buckets {
		if !b.Inf && b.LE > 0 {
			out = append(out, b.LE)
		}
	}
	return out
}

// subtractBuckets 按桶扣掉探测（夹到 0）；桶的边界与探测的边界对不上时不扣，返回 false
func subtractBuckets(buckets []slo.LatencyBucket, probe []int64) bool {
	bounds := bucketBounds(buckets)
	if len(probe) != len(bounds)+1 {
		return false
	}
	i := 0
	for k := range buckets {
		switch {
		case buckets[k].Inf:
			buckets[k].Count = max(0, buckets[k].Count-probe[len(bounds)])
		case buckets[k].LE > 0:
			buckets[k].Count = max(0, buckets[k].Count-probe[i])
			i++
		}
	}
	return true
}

// percentilesOf 按桶重算分位数（毫秒）
func percentilesOf(buckets []slo.LatencyBucket, qs ...float64) []float64 {
	bounds := bucketBounds(buckets)
	counts := make([]uint64, 0, len(bounds)+1)
	var overflow uint64
	for _, b := range buckets {
		switch {
		case b.Inf:
			overflow += uint64(max(0, b.Count))
		case b.LE > 0:
			counts = append(counts, uint64(max(0, b.Count)))
		}
	}
	counts = append(counts, overflow)
	out := make([]float64, len(qs))
	for i, q := range qs {
		out[i] = roundTo(slo.HistogramPercentile(bounds, counts, q), 2)
	}
	return out
}

// subtractLatency 延迟桶扣掉探测，重算分位数；平均延迟按探测耗时之和扣
func subtractLatency(it *slo.IngressSLO, d repository.ProbeDurations) {
	var before int64
	for _, b := range it.LatencyBuckets {
		before += b.Count
	}
	if !subtractBuckets(it.LatencyBuckets, d.Buckets) {
		return
	}
	p := percentilesOf(it.LatencyBuckets, 0.50, 0.90, 0.95, 0.99)
	it.P50Ms, it.P90Ms, it.P95Ms, it.P99Ms = p[0], p[1], p[2], p[3]
	if left := before - d.Total(); left > 0 {
		it.AvgMs = roundTo(max(0, it.AvgMs*float64(before)-d.Sum)/float64(left), 2)
	} else {
		it.AvgMs = 0
	}
}

// SubtractProbeHistory 历史曲线的每一段同样扣掉探测：次数、错误、可用性、每秒请求，延迟桶扣完重算 P95 / P99。
// 扣完一个请求都不剩的段去掉（与没有请求的段一样不出点，不画成 0% 可用）；这一段入口收到的比探测少时不扣（同上）。
// 域名对上入口条目的规则同 SubtractProbeResponses（用当前窗口的条目来对）
func SubtractProbeHistory(points []slo.SLOHistoryPoint, items []slo.IngressSLO, counts map[repository.ProbeSlot]repository.ProbeResponses,
	durations map[repository.ProbeSlot]repository.ProbeDurations, hostBackends map[string][]string, bucket time.Duration) []slo.SLOHistoryPoint {
	keyOf := map[string]string{} // 域名 → 入口条目的 ServiceKey
	for slot := range counts {
		if _, done := keyOf[slot.Host]; done {
			continue
		}
		if i := matchProbeHost(items, slot.Host, hostBackends); i >= 0 {
			keyOf[slot.Host] = items[i].ServiceKey
		} else {
			keyOf[slot.Host] = ""
		}
	}
	type pointKey struct {
		svc string
		at  int64
	}
	index := make(map[pointKey]int, len(points))
	for i := range points {
		index[pointKey{points[i].ServiceKey, points[i].Timestamp.Unix()}] = i
	}
	for slot, c := range counts {
		svc := keyOf[slot.Host]
		i, ok := index[pointKey{svc, slot.At.Unix()}]
		if svc == "" || !ok {
			continue
		}
		pt := &points[i]
		if !probesPassed(pt.TotalRequests, c) {
			continue
		}
		errorsBefore := int64(math.Round(float64(pt.TotalRequests) * pt.ErrorRate / 100))
		pt.TotalRequests = max(0, pt.TotalRequests-c.Total())
		errs := max(0, min(errorsBefore-c.Class5, pt.TotalRequests))
		pt.Availability, pt.ErrorRate = 0, 0
		if pt.TotalRequests > 0 {
			pt.Availability = roundTo(float64(pt.TotalRequests-errs)/float64(pt.TotalRequests)*100, 2)
			pt.ErrorRate = roundTo(float64(errs)/float64(pt.TotalRequests)*100, 2)
		}
		if sec := bucket.Seconds(); sec > 0 {
			pt.RPS = roundRPS(float64(pt.TotalRequests) / sec)
		}
		if d, ok := durations[slot]; ok && subtractBuckets(pt.LatencyBuckets, d.Buckets) {
			p := percentilesOf(pt.LatencyBuckets, 0.95, 0.99)
			pt.P95Ms, pt.P99Ms = p[0], p[1]
		}
	}
	kept := points[:0]
	for _, pt := range points {
		if pt.TotalRequests > 0 {
			kept = append(kept, pt)
		}
	}
	return kept
}

func subtractOne(it *slo.IngressSLO, c repository.ProbeResponses, window time.Duration) {
	byClass := map[string]int64{"2xx": c.Class2, "3xx": c.Class3, "4xx": c.Class4, "5xx": c.Class5}
	for i := range it.StatusCodes {
		if n, ok := byClass[it.StatusCodes[i].Code]; ok {
			it.StatusCodes[i].Count = max(0, it.StatusCodes[i].Count-n)
		}
	}
	it.TotalRequests = max(0, it.TotalRequests-c.Total())
	it.TotalErrors = max(0, min(it.TotalErrors-c.Class5, it.TotalRequests))
	it.SuccessRate, it.ErrorRate = 0, 0
	if it.TotalRequests > 0 {
		it.SuccessRate = roundTo(float64(it.TotalRequests-it.TotalErrors)/float64(it.TotalRequests)*100, 2)
		it.ErrorRate = roundTo(float64(it.TotalErrors)/float64(it.TotalRequests)*100, 2)
	}
	if sec := window.Seconds(); sec > 0 {
		it.RPS = roundRPS(float64(it.TotalRequests) / sec)
	}
}
