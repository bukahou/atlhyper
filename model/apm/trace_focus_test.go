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

// 按旧约定记成事件的提示词与回答不随链路详情传出；其它事件（exception 等）照常
func TestTraceDetail_DropGenAIEventContent(t *testing.T) {
	d := TraceDetail{Spans: []Span{{Events: []SpanEvent{
		{Name: "gen_ai.content.prompt", Attributes: map[string]string{"gen_ai.prompt": "secret"}},
		{Name: EventNameException, Attributes: map[string]string{AttrExceptionType: "E"}},
	}}}}
	d.DropGenAIEventContent()
	ev := d.Spans[0].Events
	if ev[0].Name != "gen_ai.content.prompt" || ev[0].Attributes != nil {
		t.Errorf("gen_ai 事件留名字、去属性：%+v", ev[0])
	}
	if ev[1].Attributes[AttrExceptionType] != "E" {
		t.Errorf("其它事件不动：%+v", ev[1])
	}
}
