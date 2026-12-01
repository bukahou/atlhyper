package apm

import (
	"math"
	"sort"
)

// LayoutSpans 按调用关系排成瀑布图的顺序（父在前、子紧跟其后，同一层按开始时间），并填上 Depth 与 OffsetMs。
// 父段不在这条链路里的（采样或上游没上报）当作根。
func LayoutSpans(spans []Span) []Span {
	if len(spans) == 0 {
		return spans
	}
	start := spans[0].Timestamp
	ids := make(map[string]bool, len(spans))
	for _, s := range spans {
		ids[s.SpanId] = true
		if s.Timestamp.Before(start) {
			start = s.Timestamp
		}
	}
	children := map[string][]int{}
	var roots []int
	for i, s := range spans {
		if s.ParentSpanId == "" || !ids[s.ParentSpanId] || s.ParentSpanId == s.SpanId {
			roots = append(roots, i)
		} else {
			children[s.ParentSpanId] = append(children[s.ParentSpanId], i)
		}
	}
	byStart := func(idx []int) {
		sort.SliceStable(idx, func(a, b int) bool { return spans[idx[a]].Timestamp.Before(spans[idx[b]].Timestamp) })
	}
	byStart(roots)
	out := make([]Span, 0, len(spans))
	seen := make(map[int]bool, len(spans))
	var walk func(i, depth int)
	walk = func(i, depth int) {
		if seen[i] {
			return // 防环
		}
		seen[i] = true
		s := spans[i]
		s.Depth = depth
		s.OffsetMs = math.Round(float64(s.Timestamp.Sub(start).Microseconds())/10) / 100
		out = append(out, s)
		kids := children[s.SpanId]
		byStart(kids)
		for _, k := range kids {
			walk(k, depth+1)
		}
	}
	for _, r := range roots {
		walk(r, 0)
	}
	// 环里没走到的段照样带上（当根）
	for i := range spans {
		if !seen[i] {
			walk(i, 0)
		}
	}
	return out
}
