package aiops

import (
	"math"
	"slices"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

const (
	// recentRequests 最近这几分钟里至少这么多个请求，错误率才只看这几分钟；不够时看长一些，直到整个窗口
	recentRequests = 100
	// recentSlowest P99 是最慢的百分之一：请求再多些才说明得了什么
	recentSlowest = 300
	// slowestApart 最近几分钟的 P99 与整个窗口的差到这么多倍才算不一样了
	slowestApart = 1.5
)

// recentSpans 从短到长依次试
var recentSpans = []time.Duration{5 * time.Minute, 10 * time.Minute}

// RecentServices 检测用的服务统计：带了每一分钟的数、最近几分钟请求又够多的，错误率、P99 换成最近几分钟自己的，
// 刚坏的不被前面好的冲淡，好了的不再挂着前面坏的。与整个窗口的差不多（差的那点碰巧也会有）时用整个窗口的，数得多、不来回跳。别的行（请求少、旧版 Agent）与每秒请求数原样，看整个 15 分钟窗口。只换统计，别的共用原来那一份
func RecentServices(otel *cluster.OTelSnapshot) *cluster.OTelSnapshot {
	if otel == nil || otel.APMServicesAt.IsZero() || !slices.ContainsFunc(otel.APMServices, func(s apm.APMService) bool { return len(s.Minutes) > 0 }) {
		return otel
	}
	out := *otel
	out.APMServices = slices.Clone(otel.APMServices)
	for i := range out.APMServices {
		recentService(&out.APMServices[i], otel.APMServicesAt)
	}
	return &out
}

func recentService(row *apm.APMService, at time.Time) {
	whole, wholeP99, failures, slowest := float64(row.ErrorCount)/float64(max(row.SpanCount, 1)), row.P99Ms, false, false
	for _, span := range recentSpans {
		from := at.Add(-span).Truncate(time.Minute)
		var sum apm.MinutesTotal
		for _, m := range row.Minutes {
			if m.Start >= from.Unix() {
				sum.Add(m)
			}
		}
		if !slowest && sum.Count >= recentSlowest {
			if p99 := sum.QuantileMs(0.99); p99 > slowestApart*wholeP99 || p99 < wholeP99/slowestApart {
				row.P99Ms = p99
			}
			slowest = true
		}
		if !failures && sum.Count >= recentRequests {
			failures = true
			if share := float64(sum.Errors) / float64(sum.Count); math.Abs(share-whole) <= 2*math.Sqrt(max(whole, 0.001)*(1-whole)/float64(sum.Count)) {
				continue
			}
			row.SpanCount, row.ErrorCount = sum.Count, sum.Errors
			row.SuccessRate = math.Round((1-float64(sum.Errors)/float64(sum.Count))*10000) / 10000
		}
	}
}
