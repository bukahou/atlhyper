package tracesteps

import (
	"cmp"
	"slices"

	"AtlHyper/model_v3/apm"
)

// slowestShare 自己花的时间占整条链路不到这么多，就没有哪一段特别慢，不指
const slowestShare = 0.2

// SlowestOwnSpan 自己花的时间（减去里面各段盖住的）最多的那一段：慢在哪就看它；没有哪一段特别突出时为空串
func SlowestOwnSpan(spans []apm.Span, totalMs float64) string {
	id, most := "", totalMs*slowestShare
	for i, own := range OwnDurations(spans) {
		if own > most {
			id, most = spans[i].SpanId, own
		}
	}
	return id
}

// coveredMs 里面各段合起来盖住父段多少毫秒（重叠的只算一次，伸到外面的不算）
func coveredMs(parent apm.Span, inside []apm.Span) float64 {
	slices.SortFunc(inside, func(a, b apm.Span) int { return cmp.Compare(a.OffsetMs, b.OffsetMs) })
	covered, reached, end := 0.0, parent.OffsetMs, parent.OffsetMs+parent.DurationMs
	for _, s := range inside {
		from, to := max(s.OffsetMs, reached), min(s.OffsetMs+s.DurationMs, end)
		if to > from {
			covered, reached = covered+to-from, to
		}
	}
	return covered
}
