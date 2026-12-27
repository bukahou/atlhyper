package aiops

import (
	"math"
	"time"

	"AtlHyper/model_v3/apm"
)

// recent_window.go 用户写的条件看的服务错误率、P95：与检测一样只看最近几分钟的（请求够多的），好了的不再挂着前面坏的

const (
	// p95Apart 最近几分钟的 P95 与整个窗口的差到这么多倍才换：差得少的来回跳，不如数得多的准
	p95Apart = 1.2
	// lastMinutes 「眼下」看最近这几分钟；至少 MinServiceRequests 个请求才说得出
	lastMinutes = 2 * time.Minute
)

// RecentWindow 一个服务最近的错误率（0–1）与 P95
type RecentWindow struct {
	ErrorRate, P95Ms float64
	// Covers 上面两个数是多长一段的合计
	Covers time.Duration
	// Last 眼下这一两分钟自己的；请求太少、没有每分钟的数时为 nil
	Last *RecentWindow
}

// RecentWindowOf at 是这份服务统计算到哪一刻（OTelSnapshot.APMServicesAt）
func RecentWindowOf(row apm.APMService, at time.Time) RecentWindow {
	out := RecentWindow{ErrorRate: 1 - row.SuccessRate, P95Ms: row.P95Ms, Covers: apm.SnapshotWindow}
	if at.IsZero() || len(row.Minutes) == 0 {
		return out
	}
	since := func(span time.Duration) (sum apm.MinutesTotal) {
		from := at.Add(-span).Truncate(time.Minute).Unix()
		for _, m := range row.Minutes {
			if m.Start >= from {
				sum.Add(m)
			}
		}
		return sum
	}
	if last := since(lastMinutes); last.Count >= MinServiceRequests {
		out.Last = &RecentWindow{ErrorRate: errorShare(last), P95Ms: last.QuantileMs(0.95), Covers: lastMinutes}
	}
	for _, span := range recentSpans {
		sum := since(span)
		if sum.Count < recentRequests {
			continue
		}
		out.Covers = span
		if !alikeShares(errorShare(sum), out.ErrorRate, sum.Count) {
			out.ErrorRate = errorShare(sum)
		}
		if p95 := sum.QuantileMs(0.95); p95 > p95Apart*out.P95Ms || p95 < out.P95Ms/p95Apart {
			out.P95Ms = p95
		}
		break
	}
	return out
}

func errorShare(sum apm.MinutesTotal) float64 {
	return float64(sum.Errors) / float64(max(sum.Count, 1))
}

// alikeShares n 个请求里的失败比例与整个窗口的 whole 差不多：差的那点碰巧也会有
func alikeShares(share, whole float64, n int64) bool {
	return math.Abs(share-whole) <= 2*math.Sqrt(max(whole, 0.001)*(1-whole)/float64(n))
}
