package apm

import (
	"testing"
	"time"
)

func TestLayoutSpans(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ms := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Millisecond) }
	spans := []Span{
		{SpanId: "db", ParentSpanId: "co", Timestamp: ms(72)},
		{SpanId: "gw", Timestamp: ms(0)},
		{SpanId: "auth", ParentSpanId: "co", Timestamp: ms(30)},
		{SpanId: "co", ParentSpanId: "gw", Timestamp: ms(26)},
		{SpanId: "orphan", ParentSpanId: "missing", Timestamp: ms(5)},
	}
	got := LayoutSpans(spans)
	order := []string{}
	for _, s := range got {
		order = append(order, s.SpanId)
	}
	want := []string{"gw", "co", "auth", "db", "orphan"}
	if len(order) != len(want) {
		t.Fatalf("顺序 %v", order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("父在前、子紧跟、同层按开始时间；父段不在的当根：%v", order)
		}
	}
	depth := map[string]int{}
	offset := map[string]float64{}
	for _, s := range got {
		depth[s.SpanId], offset[s.SpanId] = s.Depth, s.OffsetMs
	}
	if depth["gw"] != 0 || depth["co"] != 1 || depth["db"] != 2 || depth["orphan"] != 0 {
		t.Errorf("层：%v", depth)
	}
	if offset["db"] != 72 || offset["gw"] != 0 {
		t.Errorf("相对开始的毫秒：%v", offset)
	}
	if LayoutSpans(nil) != nil {
		t.Error("空的原样返回")
	}
}
