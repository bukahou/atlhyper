package apm

import (
	"cmp"
	"slices"
)

// slowestShare 自己花的时间占整条链路不到这么多，就没有哪一段特别慢，不指
const slowestShare = 0.2

// SlowestOwnSpan 自己花的时间（减去里面各段盖住的）最多的那一段：慢在哪就看它；没有哪一段特别突出时为空串
func SlowestOwnSpan(spans []Span, totalMs float64) string {
	children := map[string][]Span{}
	for _, s := range spans {
		if s.ParentSpanId != "" && s.ParentSpanId != s.SpanId {
			children[s.ParentSpanId] = append(children[s.ParentSpanId], s)
		}
	}
	id, most := "", totalMs*slowestShare
	for _, s := range spans {
		if own := s.DurationMs - coveredMs(s, children[s.SpanId]); own > most {
			id, most = s.SpanId, own
		}
	}
	return id
}

// coveredMs 里面各段合起来盖住父段多少毫秒（重叠的只算一次，伸到外面的不算）
func coveredMs(parent Span, inside []Span) float64 {
	slices.SortFunc(inside, func(a, b Span) int { return cmp.Compare(a.OffsetMs, b.OffsetMs) })
	covered, reached, end := 0.0, parent.OffsetMs, parent.OffsetMs+parent.DurationMs
	for _, s := range inside {
		from, to := max(s.OffsetMs, reached), min(s.OffsetMs+s.DurationMs, end)
		if to > from {
			covered, reached = covered+to-from, to
		}
	}
	return covered
}
