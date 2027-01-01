package tracesteps

import (
	"testing"

	"AtlHyper/model_v3/apm"
)

// 一段里两个下级重叠着跑：盖住的只算一次，伸到外面的不算
func TestOwnDurations_Overlap(t *testing.T) {
	spans := []apm.Span{pathSpan("a", "", "GET /", 0, 100), pathSpan("b", "a", "x", 10, 40), pathSpan("c", "a", "y", 30, 90)}
	own := OwnDurations(spans)
	if own[0] != 10 || own[1] != 40 || own[2] != 90 {
		t.Errorf("%v", own)
	}
}

// 时间分到四种地方：进程自己、数据库、没有记录的下游、调用方与被调方之间
func TestTraceSpentAt_Places(t *testing.T) {
	kind := func(s apm.Span, k string, peer *apm.SpanPeer, db *apm.SpanDB) apm.Span {
		s.SpanKind, s.Peer, s.DB = k, peer, db
		return s
	}
	spans := []apm.Span{
		kind(pathSpan("in", "", "GET /", 0, 1000), apm.SpanKindServer, nil, nil),
		kind(pathSpan("out", "in", "POST /pay", 0, 300), apm.SpanKindClient, &apm.SpanPeer{Service: "pay", Address: "pay:80"}, nil),
		kind(pathSpan("pay", "out", "POST /pay", 100, 100), apm.SpanKindServer, nil, nil),
		kind(pathSpan("ext", "in", "GET /rate", 300, 150), apm.SpanKindClient, &apm.SpanPeer{Address: "api.example.com:443"}, nil),
		kind(pathSpan("q1", "in", "SELECT", 450, 50), apm.SpanKindClient, nil, &apm.SpanDB{System: "mysql", Name: "shop"}),
		kind(pathSpan("q2", "in", "SELECT", 500, 30), apm.SpanKindClient, nil, &apm.SpanDB{System: "mysql", Name: "shop"}),
	}
	want := []TraceSpent{
		{Where: SpentInProcess, Service: "checkout", Ms: 570, Spans: 2},
		{Where: SpentBetween, Service: "checkout", Peer: "pay", Ms: 200, Spans: 1},
		{Where: SpentDownstream, Service: "checkout", Peer: "api.example.com:443", Ms: 150, Spans: 1},
		{Where: SpentInDatabase, Service: "checkout", Peer: "mysql:shop", Ms: 80, Spans: 2},
	}
	got := TraceSpentAt(spans)
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 处：%+v，应为 %+v", i, got[i], want[i])
		}
	}
}
