package slo

// SitePoint 全站这一刻：各入口的请求量相加、错误率按请求量加权，P95 由各入口的延迟桶相加后取分位
// （⛔ 不是各入口 P95 的加权平均：分位数不能这样平均）
type SitePoint struct {
	RPS       float64 `json:"rps"`
	ErrorRate float64 `json:"errorRate"` // 百分数
	P95Ms     float64 `json:"p95Ms"`
	// P95Known 有桶可以合（有请求却没有桶时 P95Ms 为 0）
	P95Known bool `json:"p95Known"`
}

// SiteNow 把各入口这一刻的数合成全站
func SiteNow(items []IngressSLO) SitePoint {
	var out SitePoint
	var errW float64
	for i := range items {
		out.RPS += items[i].RPS
		errW += items[i].RPS * items[i].ErrorRate
	}
	if out.RPS > 0 {
		out.ErrorRate = errW / out.RPS
	}
	if p, ok := MergedPercentiles(items, 0.95); ok {
		out.P95Ms, out.P95Known = p[0], true
	}
	return out
}

// MergedPercentiles 几个入口合起来的分位数（毫秒）：各入口的延迟桶相加后取分位（⛔ 不是各入口分位的加权平均）。
// 桶边界不一样的也能合（见 Histogram.Merged）；有请求却没有桶（旧数据）、或都没有桶时 ok = false
func MergedPercentiles(items []IngressSLO, qs ...float64) ([]float64, bool) {
	var h Histogram
	for i := range items {
		if len(items[i].LatencyBuckets) == 0 {
			if items[i].TotalRequests > 0 || items[i].RPS > 0 {
				return nil, false // 有请求却没有桶：少算它会让分位偏低
			}
			continue // 没有请求：没有桶，不影响相加
		}
		h.Add(splitBuckets(items[i].LatencyBuckets))
	}
	bounds, counts := h.Merged()
	if len(bounds) == 0 {
		return nil, false
	}
	out := make([]float64, len(qs))
	for i, q := range qs {
		out[i] = HistogramPercentile(bounds, counts, q)
	}
	return out, true
}

// splitBuckets 桶 → 边界与每桶计数（最后一个是超出最后边界的那一桶）
func splitBuckets(buckets []LatencyBucket) ([]float64, []uint64) {
	var bounds []float64
	var counts []uint64
	var overflow uint64
	for _, b := range buckets {
		switch {
		case b.Inf:
			overflow += uint64(max(0, b.Count))
		case b.LE > 0:
			bounds = append(bounds, b.LE)
			counts = append(counts, uint64(max(0, b.Count)))
		}
	}
	return bounds, append(counts, overflow)
}
