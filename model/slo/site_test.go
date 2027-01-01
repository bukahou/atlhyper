package slo

import "testing"

func buckets(counts ...int64) []LatencyBucket {
	bounds := []float64{10, 50, 100}
	out := make([]LatencyBucket, 0, len(counts))
	for i, c := range counts {
		if i < len(bounds) {
			out = append(out, LatencyBucket{LE: bounds[i], Count: c})
		} else {
			out = append(out, LatencyBucket{LE: bounds[len(bounds)-1], Count: c, Inf: true})
		}
	}
	return out
}

// 全站 = 各入口的桶相加后取分位（不是各入口 P95 的加权平均）；桶边界不一样的也合得起来
func TestSiteNow(t *testing.T) {
	items := []IngressSLO{
		{RPS: 9, ErrorRate: 0, SuccessRate: 100, P95Ms: 10, LatencyBuckets: buckets(90, 0, 0, 0)},
		{RPS: 1, ErrorRate: 10, SuccessRate: 90, P95Ms: 100, LatencyBuckets: buckets(0, 0, 10, 0)},
	}
	s := SiteNow(items)
	if s.RPS != 10 || s.ErrorRate != 1 || !s.P95Known {
		t.Fatalf("全站：%+v", s)
	}
	// 合起来 100 个请求：90 个 ≤10ms、10 个在 50–100ms；第 95 个落在 50–100 那一桶的中间
	if s.P95Ms != 75 {
		t.Errorf("全站 P95 = %v，应为 75（加权平均会是 19）", s.P95Ms)
	}
	items[1].LatencyBuckets = []LatencyBucket{{LE: 20, Count: 0}, {LE: 80, Count: 10}}
	if s := SiteNow(items); !s.P95Known || s.P95Ms <= 20 || s.P95Ms > 80 {
		t.Errorf("桶边界不一样：第 95 个落在 20–80 之间 %+v", s)
	}
	items[1].LatencyBuckets = nil
	if s := SiteNow(items); s.P95Known {
		t.Errorf("有请求却没有桶（旧数据）：算不出 %+v", s)
	}
	if s := SiteNow(nil); s.RPS != 0 || s.P95Known {
		t.Errorf("没有入口：%+v", s)
	}
}

func TestHistogramPercentile(t *testing.T) {
	if got := HistogramPercentile([]float64{10, 50, 100}, []uint64{90, 0, 10, 0}, 0.95); got != 75 {
		t.Errorf("got %v", got)
	}
}
