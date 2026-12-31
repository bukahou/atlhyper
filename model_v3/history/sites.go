package history

import (
	"cmp"
	"slices"
	"strings"

	"AtlHyper/model_v3/slo"
)

// CompareSites 按时间、再按后端排
func CompareSites(a, b SiteHour) int {
	return cmp.Or(cmp.Compare(a.Hour, b.Hour), strings.Compare(a.Backend, b.Backend))
}

// SiteLatencyOf 入口的延迟桶 → 存的写法；没有桶时为 nil
func SiteLatencyOf(buckets []slo.LatencyBucket) *SiteLatency {
	bounds, counts := slo.SplitBuckets(buckets)
	if len(bounds) == 0 {
		return nil
	}
	return &SiteLatency{Bounds: bounds, Counts: counts}
}

// AddSite 把同一个后端的另一段并进来：个数相加，耗时分布逐桶相加（边界不一样的见 slo.Histogram.Merged），域名取并集
func (s *SiteHour) AddSite(o SiteHour) {
	s.Requests += o.Requests
	s.Errors += o.Errors
	s.ClientErrors += o.ClientErrors
	s.Latency = s.Latency.Merged(o.Latency)
	for _, h := range o.Hosts {
		if i, had := slices.BinarySearch(s.Hosts, h); !had {
			s.Hosts = slices.Insert(slices.Clip(s.Hosts), i, h)
		}
	}
}

// Merged 两份合成一份新的（两份原来的都不动）；nil 当没有
func (l *SiteLatency) Merged(o *SiteLatency) *SiteLatency {
	if l == nil || o == nil {
		return cmp.Or(l, o)
	}
	var h slo.Histogram
	h.Add(l.Bounds, l.Counts)
	h.Add(o.Bounds, o.Counts)
	bounds, counts := h.Merged()
	return &SiteLatency{Bounds: bounds, Counts: counts}
}

// QuantileMs 分位数（毫秒）；一个请求都没有、入口没给分布时 ok 为假
func (l *SiteLatency) QuantileMs(q float64) (ms float64, ok bool) {
	if l == nil {
		return 0, false
	}
	var total uint64
	for _, n := range l.Counts {
		total += n
	}
	if total == 0 {
		return 0, false
	}
	return slo.HistogramPercentile(l.Bounds, l.Counts, q), true
}

// Buckets 换回入口的延迟桶
func (l *SiteLatency) Buckets() []slo.LatencyBucket {
	if l == nil {
		return nil
	}
	out := make([]slo.LatencyBucket, 0, len(l.Counts))
	for i, n := range l.Counts {
		b := slo.LatencyBucket{Count: int64(n)}
		if i < len(l.Bounds) {
			b.LE = l.Bounds[i]
		} else {
			b.LE, b.Inf = l.Bounds[len(l.Bounds)-1], true
		}
		out = append(out, b)
	}
	return out
}
