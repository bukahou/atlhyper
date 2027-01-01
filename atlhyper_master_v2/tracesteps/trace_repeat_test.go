package tracesteps

import (
	"fmt"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

var repeatBase = time.Date(2027, 2, 1, 3, 0, 0, 0, time.UTC)

// child 根下面第 ms 毫秒开始的一段
func child(id, operation, statement string, ms int, over ...func(*apm.Span)) apm.Span {
	s := apm.Span{SpanId: id, ParentSpanId: "root", ServiceName: "checkout", SpanKind: "SPAN_KIND_CLIENT", Operation: operation, SpanName: operation,
		Timestamp: repeatBase.Add(time.Duration(ms) * time.Millisecond), DurationMs: 4, StatusCode: "Unset", DB: &apm.SpanDB{System: "postgresql", Statement: statement}}
	for _, f := range over {
		f(&s)
	}
	return s
}

func TestRepeatedRuns(t *testing.T) {
	root := apm.Span{SpanId: "root", ServiceName: "checkout", Operation: "POST /checkout", Timestamp: repeatBase, DurationMs: 500}
	failed := func(s *apm.Span) { s.StatusCode = "Error" }
	run := func(from, n int, op, statement string, over ...func(*apm.Span)) []apm.Span {
		out := []apm.Span{}
		for i := range n {
			out = append(out, child(fmt.Sprintf("s%02d", from+i), op, statement, (from+i)*10, over...))
		}
		return out
	}
	cases := []struct {
		name  string
		spans [][]apm.Span
		want  string // 第一段×几段，空格分开
	}{
		{"连着的同一种查询合起来", [][]apm.Span{run(1, 5, "select orders", "SELECT * FROM orders WHERE id = $1")}, "s01×5"},
		{"只有值不同的算同一种", [][]apm.Span{run(1, 1, "select orders", "SELECT * FROM orders WHERE id = 17"), run(2, 1, "select orders", "SELECT * FROM orders WHERE id = 42"), run(3, 1, "select orders", "SELECT * FROM orders WHERE  id = 'a''b'")}, "s01×3"},
		{"IN 里的个数不同也算同一种", [][]apm.Span{run(1, 1, "select orders", "SELECT * FROM orders WHERE id IN (1, 2)"), run(2, 1, "select orders", "SELECT * FROM orders WHERE id IN (?, ?, ?)"), run(3, 1, "select orders", "SELECT * FROM orders WHERE id IN (3)")}, "s01×3"},
		{"不到三段的不合", [][]apm.Span{run(1, 2, "select orders", "SELECT 1")}, ""},
		{"语句不同的不算", [][]apm.Span{run(1, 3, "select orders", "SELECT id FROM orders"), run(4, 3, "select orders", "SELECT total FROM orders")}, "s01×3 s04×3"},
		{"中间隔着别的：分成两组", [][]apm.Span{run(1, 3, "select orders", "SELECT 1"), run(4, 1, "GET key", ""), run(5, 3, "select orders", "SELECT 1")}, "s01×3 s05×3"},
		{"出错的单独留着", [][]apm.Span{run(1, 3, "select orders", "SELECT 1"), run(4, 1, "select orders", "SELECT 1", failed), run(5, 4, "select orders", "SELECT 1")}, "s01×3 s05×4"},
		{"没有语句的按操作名", [][]apm.Span{run(1, 4, "GET cart", "")}, "s01×4"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			spans := []apm.Span{root}
			for _, part := range c.spans {
				spans = append(spans, part...)
			}
			got := ""
			for _, r := range RepeatedRuns(apm.LayoutSpans(spans)) {
				if got != "" {
					got += " "
				}
				got += fmt.Sprintf("%s×%d", r.FirstSpanID, r.Count)
			}
			if got != c.want {
				t.Errorf("got %q want %q", got, c.want)
			}
		})
	}
}

// 带下级的段不合（合起来就看不到下级了）；耗时从第一段开始算到最后结束的那段
func TestRepeatedRuns_LeavesAndTimes(t *testing.T) {
	root := apm.Span{SpanId: "root", Operation: "POST /checkout", Timestamp: repeatBase, DurationMs: 500}
	calls := []apm.Span{root}
	for i := range 4 {
		call := child(fmt.Sprintf("c%d", i), "GET /items", "", i*20)
		call.DB = nil
		calls = append(calls, call, apm.Span{SpanId: fmt.Sprintf("k%d", i), ParentSpanId: call.SpanId, ServiceName: "catalog", Operation: "GET /items", Timestamp: call.Timestamp, DurationMs: 3})
	}
	if runs := RepeatedRuns(apm.LayoutSpans(calls)); len(runs) != 0 {
		t.Errorf("带下级的不合：%+v", runs)
	}
	slow := func(ms float64) func(*apm.Span) { return func(s *apm.Span) { s.DurationMs = ms } }
	runs := RepeatedRuns(apm.LayoutSpans([]apm.Span{root, child("a", "select orders", "", 10, slow(60)), child("b", "select orders", "", 20, slow(5)), child("c", "select orders", "", 30, slow(8))}))
	if len(runs) != 1 || runs[0].OffsetMs != 10 || runs[0].ElapsedMs != 60 || runs[0].SlowestMs != 60 {
		t.Errorf("耗时 %+v", runs)
	}
	if none := RepeatedRuns(nil); none == nil || len(none) != 0 {
		t.Error("没有时是空列表")
	}
}
