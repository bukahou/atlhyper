package apm

import "testing"

func TestTraceDetail_FocusSpan(t *testing.T) {
	ok := TraceDetail{Spans: []Span{{SpanId: "root"}, {SpanId: "a"}}}
	if ok.FirstErrorSpan() != nil || ok.FocusSpanID() != "root" {
		t.Errorf("没有出错的：选根，%v %q", ok.FirstErrorSpan(), ok.FocusSpanID())
	}
	bad := TraceDetail{Spans: []Span{{SpanId: "root"}, {SpanId: "a", StatusCode: StatusCodeError}, {SpanId: "b", StatusCode: StatusCodeError}}}
	if s := bad.FirstErrorSpan(); s == nil || s.SpanId != "a" || bad.FocusSpanID() != "a" {
		t.Errorf("选第一段出错的：%v %q", s, bad.FocusSpanID())
	}
	if (&TraceDetail{}).FocusSpanID() != "" {
		t.Error("没有段：空串")
	}
}
