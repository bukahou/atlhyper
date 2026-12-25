package apm

import "math"

// SlowPath 一条请求里最费时的一条路：从入口到自己花时间最多的那一段（或连着重复的那一组），别的只给个数与时长
type SlowPath struct {
	SpanIDs []string `json:"spanIds"` // 按链路里的先后
	// OtherSpans 不在这条路上的有几段；OtherMs 它们自己花的时间（减去里面各段）加起来
	OtherSpans int     `json:"otherSpans"`
	OtherMs    float64 `json:"otherMs"`
}

// SlowPathOf 见 SlowPath；spans 是 LayoutSpans 排好的
func SlowPathOf(spans []Span) SlowPath {
	out := SlowPath{SpanIDs: []string{}}
	if len(spans) == 0 {
		return out
	}
	children, at := map[string][]Span{}, map[string]int{}
	for i, s := range spans {
		at[s.SpanId] = i
		if s.ParentSpanId != "" && s.ParentSpanId != s.SpanId {
			children[s.ParentSpanId] = append(children[s.ParentSpanId], s)
		}
	}
	own := make([]float64, len(spans))
	slowest := 0
	for i, s := range spans {
		if own[i] = s.DurationMs - coveredMs(s, children[s.SpanId]); own[i] > own[slowest] {
			slowest = i
		}
	}
	from, count, most := slowest, 1, own[slowest]
	for _, run := range RepeatedRuns(spans) { // 单看每一次都不慢，连着查几十次加起来才慢
		if run.ElapsedMs > most {
			from, count, most = at[run.FirstSpanID], run.Count, run.ElapsedMs
		}
	}
	onPath := make([]bool, len(spans))
	for i := range count {
		onPath[from+i] = true
	}
	for i, ok := at[spans[from].ParentSpanId]; ok && !onPath[i]; i, ok = at[spans[i].ParentSpanId] {
		onPath[i] = true
	}
	for i, s := range spans {
		if onPath[i] {
			out.SpanIDs = append(out.SpanIDs, s.SpanId)
			continue
		}
		out.OtherSpans++
		out.OtherMs += own[i]
	}
	out.OtherMs = math.Round(out.OtherMs*100) / 100
	return out
}
