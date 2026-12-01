package insight

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

type fakeTrace struct{ d *apm.TraceDetail }

func (f fakeTrace) TraceDetail(context.Context, string, string) (*apm.TraceDetail, error) {
	return f.d, nil
}

func TestTraceInsight(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	res := apm.SpanResource{NamespaceName: "shop"}
	slow := &apm.TraceDetail{DurationMs: 1000, SpanCount: 3, ServiceCount: 2, Spans: []apm.Span{
		{SpanId: "a", ServiceName: "gateway", SpanName: "GET /buy", DurationMs: 1000, Timestamp: t0, Resource: res},
		{SpanId: "b", ParentSpanId: "a", ServiceName: "checkout", SpanName: "charge", DurationMs: 900, Timestamp: t0, Resource: res},
		{SpanId: "c", ParentSpanId: "b", ServiceName: "checkout", SpanName: "SELECT", DurationMs: 100, Timestamp: t0},
	}}
	in := traceInsight(slow)
	if in.Headline.Code != CodeTraceSlowest || in.Headline.Params["service"] != "checkout" || in.Headline.Params["pct"] != 80.0 || in.Tone != model.ToneOK {
		t.Errorf("自身耗时最长的是 checkout 的 charge（900 − 100 = 800，占 80%%）：%+v", in.Headline)
	}
	if len(in.Actions) != 1 || in.Actions[0].Target.Ref != "shop/checkout" || in.Detail[0].Code != CodeTraceShape {
		t.Errorf("去看服务、补一句整条链路：%+v %+v", in.Actions, in.Detail)
	}
	failed := *slow
	failed.Spans = append([]apm.Span(nil), slow.Spans...)
	failed.Spans[2].StatusCode = apm.StatusCodeError
	failed.Spans[2].Error = &apm.SpanError{Message: "connection refused"}
	in = traceInsight(&failed)
	if in.Headline.Code != CodeTraceFailed || in.Detail[0].Params["message"] != "connection refused" || in.Tone != model.ToneCrit || len(in.Actions) != 0 {
		t.Errorf("出错的那一段没有命名空间：不给去看服务的按钮 %+v %+v", in.Headline, in.Actions)
	}
	if _, err := buildTrace(context.Background(), fakeTrace{d: &apm.TraceDetail{}}, Request{ClusterID: "c1", Key: "t1"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("没有段：%v", err)
	}
}
