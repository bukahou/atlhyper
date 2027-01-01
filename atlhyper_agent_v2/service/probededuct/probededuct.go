// Package probededuct 从入口的请求数与延迟里扣掉 AtlHyper 自己的外部探测。只算数，不查库：两边的数都由调用方查好了给进来
package probededuct

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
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
// 扣减量是探测次数与入口请求数里较小的那个（扣到 0 为止）：只有探测在访问的入口，两个数几乎相等，
// 按「够扣才扣」判时会在全扣与不扣之间跳，同一时刻各窗口的结果对不上。代价是探测没全经过这个入口时会多扣几个。
func SubtractProbeResponses(items []slo.IngressSLO, counts map[string]repository.ProbeResponses, durations map[string]repository.ProbeDurations, hostBackends map[string][]string, window time.Duration) {
	for host, c := range counts {
		if c.Total() == 0 {
			continue
		}
		if match := matchProbeHost(items, host, hostBackends); match >= 0 {
			subtractOne(&items[match], c, window)
			if d, ok := durations[host]; ok {
				subtractLatency(&items[match], d)
			}
		}
	}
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

// LatencyBounds 要按哪些边界问探测的耗时：这些条目与历史各段用到的边界合起来（不含超出的那一桶），从小到大。
// 几种入口分的档不一样，各自的边界都在里面，扣的时候按各自的档合回去
func LatencyBounds(items []slo.IngressSLO, history []slo.SLOHistoryPoint) []float64 {
	var out []float64
	add := func(buckets []slo.LatencyBucket) {
		for _, b := range bucketBounds(buckets) {
			if i, found := slices.BinarySearch(out, b); !found {
				out = slices.Insert(out, i, b)
			}
		}
	}
	for i := range items {
		add(items[i].LatencyBuckets)
	}
	for i := range history {
		add(history[i].LatencyBuckets)
	}
	return out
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

// regroup 探测的耗时合到这几档里（最后一格是超出的）；有一个边界没有按它问过时说不出，返回 nil
func regroup(probe repository.ProbeDurations, bounds []float64) []int64 {
	if len(bounds) == 0 || len(probe.Buckets) != len(probe.Bounds)+1 {
		return nil
	}
	out := make([]int64, 0, len(bounds)+1)
	next := 0
	for _, bound := range bounds {
		at := slices.Index(probe.Bounds, bound)
		if at < next {
			return nil
		}
		out = append(out, sumOf(probe.Buckets[next:at+1]))
		next = at + 1
	}
	return append(out, sumOf(probe.Buckets[next:]))
}

func sumOf(counts []int64) (total int64) {
	for _, n := range counts {
		total += n
	}
	return total
}

// subtractBuckets 按桶扣掉探测（夹到 0）；探测没有按这几个边界问过时不扣，返回 false
func subtractBuckets(buckets []slo.LatencyBucket, durations repository.ProbeDurations) bool {
	bounds := bucketBounds(buckets)
	probe := regroup(durations, bounds)
	if probe == nil {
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
		out[i] = apm.RoundTo(slo.HistogramPercentile(bounds, counts, q), 2)
	}
	return out
}

// subtractLatency 延迟桶扣掉探测，重算分位数；平均延迟按探测耗时之和扣
func subtractLatency(it *slo.IngressSLO, d repository.ProbeDurations) {
	var before int64
	for _, b := range it.LatencyBuckets {
		before += b.Count
	}
	if !subtractBuckets(it.LatencyBuckets, d) {
		return
	}
	p := percentilesOf(it.LatencyBuckets, 0.95, 0.99)
	it.P95Ms, it.P99Ms = p[0], p[1]
	if left := before - d.Total(); left > 0 {
		it.AvgMs = apm.RoundTo(max(0, it.AvgMs*float64(before)-d.Sum)/float64(left), 2)
	} else {
		it.AvgMs = 0
	}
}

// SubtractProbeHistory 历史曲线的每一段同样扣掉探测：次数、5xx 与 4xx 的个数（按确切的个数扣）、可用性、每秒请求，延迟桶扣完重算 P95 / P99。
// 扣完一个请求都不剩的段去掉（与没有请求的段一样不出点，不画成 0% 可用）；扣到 0 为止（同上）。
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
		pt.TotalRequests = max(0, pt.TotalRequests-c.Total())
		errs := max(0, min(pt.TotalErrors-c.Class5, pt.TotalRequests))
		pt.TotalErrors = errs
		pt.ClientErrors = max(0, min(pt.ClientErrors-c.Class4, pt.TotalRequests-errs))
		pt.Availability, pt.ErrorRate = 0, 0
		if pt.TotalRequests > 0 {
			pt.Availability = apm.RoundTo(float64(pt.TotalRequests-errs)/float64(pt.TotalRequests)*100, 2)
			pt.ErrorRate = apm.RoundTo(float64(errs)/float64(pt.TotalRequests)*100, 2)
		}
		if sec := bucket.Seconds(); sec > 0 {
			pt.RPS = apm.RoundRPS(float64(pt.TotalRequests) / sec)
		}
		if d, ok := durations[slot]; ok && subtractBuckets(pt.LatencyBuckets, d) {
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
		it.SuccessRate = apm.RoundTo(float64(it.TotalRequests-it.TotalErrors)/float64(it.TotalRequests)*100, 2)
		it.ErrorRate = apm.RoundTo(float64(it.TotalErrors)/float64(it.TotalRequests)*100, 2)
	}
	if sec := window.Seconds(); sec > 0 {
		it.RPS = apm.RoundRPS(float64(it.TotalRequests) / sec)
	}
}
