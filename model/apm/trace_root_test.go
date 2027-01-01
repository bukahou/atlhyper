package apm

import (
	"testing"
	"time"
)

// 上游只传 traceparent（没上报自己的段）、两台机器时钟差 1 毫秒：下游的入口段比网关的早，根仍是网关那一段
func TestPickRoot_ClockSkew(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 11, 28, 14, 0, time.UTC)
	ids := []string{"gw-server", "gw-client", "auth-server", "gw-client2", "media-server"}
	cands := []RootCandidate{
		{SpanID: "auth-server", ParentSpanID: "gw-client", Service: "auth", Operation: "POST /auth.v1.AuthService/Verify", Timestamp: t0},
		{SpanID: "gw-server", ParentSpanID: "f00dfeedf00dfeed", Service: "gateway", Operation: "GET /api/v2/detail/drama/{id}", Timestamp: t0.Add(time.Millisecond)},
		{SpanID: "media-server", ParentSpanID: "gw-client2", Service: "media", Operation: "POST /media.v1.DramaService/GetByID", Timestamp: t0.Add(3 * time.Millisecond)},
	}
	got, ok := PickRoot(ids, cands)
	if !ok || got.SpanID != "gw-server" {
		t.Errorf("根应是网关的入口段，得到 %+v", got)
	}
}

func TestPickRoot(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	// 没有父段的那一段是根（链路里有不是入口段的根，如定时任务）
	got, _ := PickRoot([]string{"job", "svc"}, []RootCandidate{
		{SpanID: "svc", ParentSpanID: "job", Service: "api", Timestamp: t0.Add(-time.Millisecond)},
		{SpanID: "job", Service: "cron", Timestamp: t0},
	})
	if got.SpanID != "job" {
		t.Errorf("没有父段的那一段是根：%+v", got)
	}
	// 几个根时取最早的
	got, _ = PickRoot([]string{"a", "b"}, []RootCandidate{{SpanID: "b", Timestamp: t0.Add(time.Second)}, {SpanID: "a", Timestamp: t0}})
	if got.SpanID != "a" {
		t.Errorf("几个根取最早的：%+v", got)
	}
	// 根那一段还没入库（候选的父段都在链路里）：取候选里最早的
	got, _ = PickRoot([]string{"c1", "x", "c2"}, []RootCandidate{{SpanID: "x", ParentSpanID: "c2", Timestamp: t0.Add(time.Second)}, {SpanID: "c1", ParentSpanID: "x", Timestamp: t0}})
	if got.SpanID != "c1" {
		t.Errorf("认不出根时取最早的：%+v", got)
	}
	if _, ok := PickRoot(nil, nil); ok {
		t.Error("没有候选时 ok = false")
	}
}

// 链路详情的瀑布图与列表同一个判法：排在最上面的就是 PickRoot 认的那一段
func TestPickRoot_MatchesLayout(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	spans := []Span{
		{SpanId: "auth-server", ParentSpanId: "gw-client", ServiceName: "auth", SpanKind: SpanKindServer, Timestamp: t0},
		{SpanId: "gw-client", ParentSpanId: "gw-server", ServiceName: "gateway", SpanKind: SpanKindClient, Timestamp: t0.Add(-500 * time.Microsecond)},
		{SpanId: "gw-server", ParentSpanId: "f00dfeedf00dfeed", ServiceName: "gateway", SpanKind: SpanKindServer, Timestamp: t0.Add(time.Millisecond)},
	}
	laid := LayoutSpans(spans)
	ids := []string{}
	cands := []RootCandidate{}
	for _, s := range spans {
		ids = append(ids, s.SpanId)
		if s.SpanKind == SpanKindServer {
			cands = append(cands, RootCandidate{SpanID: s.SpanId, ParentSpanID: s.ParentSpanId, Timestamp: s.Timestamp})
		}
	}
	got, _ := PickRoot(ids, cands)
	if laid[0].SpanId != got.SpanID {
		t.Errorf("瀑布图最上面 %s，列表认的根 %s", laid[0].SpanId, got.SpanID)
	}
}
