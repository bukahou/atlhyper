package tracesteps

import (
	"testing"

	"AtlHyper/model_v3/apm"
)

func TestSlowestOwnSpan(t *testing.T) {
	span := func(id, parent string, offset, ms float64) apm.Span {
		return apm.Span{SpanId: id, ParentSpanId: parent, OffsetMs: offset, DurationMs: ms}
	}
	login := []apm.Span{span("gateway", "", 0, 1890), span("login", "gateway", 10, 1860), span("find", "login", 20, 12), span("hash", "login", 60, 1520), span("token", "login", 1700, 3)}
	if got := SlowestOwnSpan(login, 1890); got != "hash" {
		t.Errorf("时间花在核对密码那一段：%q", got)
	}
	parallel := []apm.Span{span("root", "", 0, 100), span("a", "root", 0, 60), span("b", "root", 30, 60)}
	if got := SlowestOwnSpan(parallel, 100); got != "a" {
		t.Errorf("两段重叠的只算一次：%q", got)
	}
	even := []apm.Span{span("root", "", 0, 100)}
	for i := range 10 {
		even = append(even, span(string(rune('a'+i)), "root", float64(i*10), 10))
	}
	if got := SlowestOwnSpan(even, 100); got != "" {
		t.Errorf("没有哪一段突出就不指：%q", got)
	}
}
