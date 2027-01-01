package tracesteps

import (
	"fmt"
	"slices"
	"testing"

	"AtlHyper/model_v3/apm"
)

func pathSpan(id, parent, op string, offset, ms float64) apm.Span {
	return apm.Span{SpanId: id, ParentSpanId: parent, ServiceName: "checkout", Operation: op, OffsetMs: offset, DurationMs: ms}
}

// 一条请求四十多段，真正慢的在第三层：只留入口到它的那几段，其余给个数与时长
func TestSlowPathOf_EntryToSlowest(t *testing.T) {
	spans := []apm.Span{pathSpan("gw", "", "POST /orders", 0, 2000), pathSpan("co", "gw", "POST /orders", 10, 1980)}
	for i := range 40 { // 前面一串各不相同的小步骤
		spans = append(spans, pathSpan(fmt.Sprintf("s%d", i), "co", fmt.Sprintf("step %d", i), 20+float64(i)*5, 4))
	}
	spans = append(spans, pathSpan("pay", "co", "POST /pay", 300, 1600), pathSpan("sql", "pay", "SELECT orders", 320, 1500), pathSpan("after", "co", "publish", 1950, 20))
	p := SlowPathOf(spans)
	if !slices.Equal(p.SpanIDs, []string{"gw", "co", "pay", "sql"}) {
		t.Errorf("%v", p.SpanIDs)
	}
	if p.OtherSpans != 41 || p.OtherMs != 180 {
		t.Errorf("另外 %d 段，一共 %v 毫秒", p.OtherSpans, p.OtherMs)
	}
}

// 慢在同一条查询连着查了几十次：那一组整个算在路上
func TestSlowPathOf_RepeatedQueries(t *testing.T) {
	spans := []apm.Span{pathSpan("h1", "", "GET /recommendations", 0, 1040), pathSpan("h2", "h1", "GET /related", 14, 1010)}
	want := []string{"h1", "h2"}
	for i := range 24 {
		s := pathSpan(fmt.Sprintf("r%d", i), "h2", "SELECT candidates", 60+float64(i)*36, 30)
		s.DB = &apm.SpanDB{System: "postgresql", Statement: "SELECT * FROM candidates WHERE id = $1"}
		spans, want = append(spans, s), append(want, s.SpanId)
	}
	spans = append(spans, pathSpan("q2", "h2", "SELECT items", 940, 62))
	p := SlowPathOf(spans)
	if !slices.Equal(p.SpanIDs, want) || p.OtherSpans != 1 || p.OtherMs != 62 {
		t.Errorf("%v 另外 %d 段 %v 毫秒", p.SpanIDs, p.OtherSpans, p.OtherMs)
	}
}

// 上级不在这条链路里（丢了）的当作入口；一段都没有时是空的
func TestSlowPathOf_BrokenAndEmpty(t *testing.T) {
	if p := SlowPathOf([]apm.Span{pathSpan("b", "lost", "GET /", 0, 9)}); !slices.Equal(p.SpanIDs, []string{"b"}) || p.OtherSpans != 0 {
		t.Errorf("%+v", p)
	}
	if p := SlowPathOf(nil); p.SpanIDs == nil || len(p.SpanIDs) != 0 {
		t.Errorf("%+v", p)
	}
	loop := []apm.Span{pathSpan("a", "b", "x", 0, 9), pathSpan("b", "a", "y", 0, 9)}
	if p := SlowPathOf(loop); len(p.SpanIDs) != 2 {
		t.Errorf("上下级绕成圈也停得下来：%+v", p)
	}
}
