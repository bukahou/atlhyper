package query

import (
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/convert"
	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/services/tracesteps"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
)

// fixtureOperations 链路页：几个服务的接口清单（有失败的、有比平时慢的、有只送来一部分链路的），与点开其中一个看到的
func fixtureOperations(t *testing.T) (*model.TraceOperations, *model.OperationLatency, model.OperationRequests) {
	t.Helper()
	at := time.Date(2027, 2, 1, 2, 58, 0, 0, time.UTC)
	row := func(service, name string, count, failed int64, avg, p50, p95 float64) apm.OperationStats {
		return apm.OperationStats{ServiceName: service, Namespace: "shop", Environment: "prod", OperationName: name, SpanCount: count, ErrorCount: failed, SuccessRate: 1 - float64(failed)/float64(count), AvgDurationMs: avg, P50Ms: p50, P95Ms: p95}
	}
	sampled := row("recommendation-engine-worker", "GET /api/v1/recommendations/{customerId}/products/{productId}/related", 9, 0, 88, 71, 240)
	sampled.Weight = 10
	rows := []apm.OperationStats{
		row("checkout", "POST /api/v1/orders/{orderId}/payments", 107, 4, 236, 203, 1240), row("web", "GET /products/{productId}/recommendations", 214, 0, 48, 34, 61), sampled,
		row("catalog", "GET /api/v1/catalog/items/{itemId}", 412, 0, 9, 6, 31), row("cart", "GET /cart", 380, 0, 4, 3, 9), row("payments", "POST /api/v1/authorize", 107, 0, 31, 28, 58),
		row("inventory", "GET /stock/{sku}", 90, 0, 7, 5, 18), row("search", "GET /search", 61, 0, 52, 40, 130), row("web", "GET /healthz", 90, 0, 0.4, 0.3, 0.9),
	}
	operations := convert.TraceOperations(rows, apm.ServiceScope{}, nil, map[apm.ServiceRef]float64{{Namespace: "shop", Name: "checkout", Environment: "prod"}: 900, {Namespace: "shop", Name: "web", Environment: "prod"}: 400}, "")
	operations.Window = model.WindowBetween(at.Add(-13*time.Minute), at.Add(2*time.Minute))
	var parts []apm.RequestStats
	for _, one := range []struct {
		ms float64
		n  int
	}{{104, 6}, {128, 14}, {160, 25}, {198, 22}, {240, 15}, {300, 9}, {390, 5}, {520, 3}, {700, 2}, {1240, 4}, {2100, 1}, {5002, 1}} {
		ns := uint64(one.ms * 1e6)
		encoded, err := apm.EncodeLatencyCounts([]uint16{apm.LatencyBucketOf(ns)}, []uint64{uint64(one.n)})
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, apm.RequestStats{Count: int64(one.n), SumNs: ns * uint64(one.n), MinNs: ns, MaxNs: ns, Latency: encoded})
	}
	spread, err := convert.OperationSpreadOf(parts)
	if err != nil {
		t.Fatal(err)
	}
	requests := func(failed bool, ms ...float64) []model.OperationRequest {
		var out []apm.OperationRequest
		for i, v := range ms {
			status := "200"
			if failed {
				status = "504"
			}
			out = append(out, apm.OperationRequest{TraceID: fmt.Sprintf("0af7651916cd43dd8448eb211c8031%02x", 0x9c+i), Timestamp: at.Add(-time.Duration(i) * 97 * time.Second), DurationMs: v, Failed: failed, Status: status})
		}
		return convert.OperationRequests(out, spread)
	}
	return operations, convert.OperationLatency(spread, nil), model.OperationRequests{Slowest: requests(false, 2100, 1240, 1240, 1240, 700), Failed: requests(true, 5002, 1240, 300, 128)}
}

func fixtureTrace() *apm.TraceDetail {
	at := time.Date(2026, 12, 4, 10, 29, 49, 0, time.UTC)
	n := 0
	var spans []apm.Span
	add := func(parent, service, kind, op string, from, ms float64, f func(*apm.Span)) string {
		n++
		s := apm.Span{Timestamp: at.Add(time.Duration(from * float64(time.Millisecond))), TraceId: "4bf92f3577b34da6a3ce929d0e0e4736", SpanId: fmt.Sprintf("s%d", n), ParentSpanId: parent, SpanName: op, Operation: op, SpanKind: kind,
			ServiceName: "shop-" + service + "-dev", Duration: int64(ms * 1e6), DurationMs: ms, StatusCode: "Unset", Events: []apm.SpanEvent{}, Resource: apm.SpanResource{NamespaceName: "shop-dev", ServiceNamespace: "shop-dev", Environment: "dev", PodName: "shop-" + service + "-7c9f8d6b5-x2x4z", NodeName: "node-1"}}
		if f != nil {
			f(&s)
		}
		spans = append(spans, s)
		return s.SpanId
	}
	rpc := func(parent, from, to, service, method string, off, ms float64) string {
		set := func(s *apm.Span) {
			s.RPC = &apm.SpanRPC{System: "grpc", Service: "shop." + to + ".v1." + service, Method: method}
		}
		c := add(parent, from, "Client", "shop."+to+".v1."+service+"/"+method, off, ms, set)
		return add(c, to, "Server", "shop."+to+".v1."+service+"/"+method, off+0.6, ms-1.1, set)
	}
	query := func(parent, who, system, op, table, stmt string, off, ms float64) {
		add(parent, who, "Client", op+" "+table, off, ms, func(s *apm.Span) {
			s.DB = &apm.SpanDB{System: system, Name: "shop", Operation: op, Table: table, Statement: stmt}
		})
	}
	g := add("", "gateway", "Server", "GET /browse/library", 0, 188.6, func(s *apm.Span) { s.HTTP = &apm.SpanHTTP{Method: "GET", Route: "/browse/library", StatusCode: 200} })
	rpc(g, "gateway", "auth", "AuthService", "Verify", 0.2, 1.9)
	u := rpc(g, "gateway", "user", "UserService", "GetPermissions", 3.3, 11.1)
	for i, op := range []string{"GET", "GET", "SET"} {
		query(u, "user", "redis", op, "", "", 7.1+float64(i)*2, 1.6)
	}
	query(u, "user", "mysql", "SELECT", "user_permissions", "SELECT * FROM user_permissions WHERE user_id = ?", 8.3+4.5, 1)
	for _, x := range []struct {
		m        string
		off, ms  float64
		t        string
		cnt, sel float64
	}{{"MusicService/ListAlbumsByOrder", 14.7, 85.6, "music_album", 12.3, 68.2}, {"DramaService/ListByOrder", 15.5, 85.2, "drama", 9.7, 70.4}} {
		var service, method string
		for i := range x.m {
			if x.m[i] == '/' {
				service, method = x.m[:i], x.m[i+1:]
			}
		}
		md := rpc(g, "gateway", "media", service, method, x.off, x.ms)
		query(md, "media", "mysql", "SELECT", x.t, "SELECT COUNT(*) FROM "+x.t, x.off+2.3, x.cnt)
		query(md, "media", "mysql", "SELECT", x.t, "SELECT id, title FROM "+x.t+" ORDER BY updated_at DESC LIMIT 24", x.off+2.3+x.cnt, x.sel)
	}
	for i := range 4 {
		rpc(g, "gateway", "media", "AnimeService", "ListByOrder", 15.1+float64(i), 20+float64(i))
	}
	rpc(g, "gateway", "history", "HistoryService", "ListRecordedTypes", 15.9, 3.6)
	rpc(g, "gateway", "favorite", "FavoriteService", "ListFavoritableTypes", 16.4, 2)
	l := rpc(g, "gateway", "library", "LibraryService", "ListFollowUpdates", 101.2, 86.4)
	query(l, "library", "mysql", "SELECT", "follows", "SELECT * FROM follows WHERE user_id = ?", 105.9, 13.1)
	rpc(l, "library", "media", "AnimeService", "ListByIDs", 119.2, 15.9)
	h := rpc(l, "library", "history", "HistoryService", "List", 135.3, 51.5)
	query(h, "history", "mysql", "SELECT", "ranked", "SELECT * FROM ranked WHERE type = 'anime'", 141.1, 12)
	query(h, "history", "mysql", "SELECT", "ranked", "SELECT * FROM ranked WHERE type = 'drama'", 155, 14.2)
	rpc(h, "history", "media", "AnimeService", "ListByIDs", 170.3, 13.3)
	return &apm.TraceDetail{TraceId: "4bf92f3577b34da6a3ce929d0e0e4736", DurationMs: 188.6, ServiceCount: 7, SpanCount: len(spans), Spans: apm.LayoutSpans(spans)}
}

func TestWebFixtures_Traces(t *testing.T) {
	trace := fixtureTrace()
	operations, latency, requests := fixtureOperations(t)
	querytest.CheckWebFixtures(t, map[string]any{
		"trace-operations": operations, "operation-latency": latency, "operation-requests": requests,
		"trace": map[string]any{"traceId": trace.TraceId, "durationMs": trace.DurationMs, "serviceCount": 7, "spanCount": len(trace.Spans), "spans": trace.Spans, "hasError": false, "focusSpanId": trace.Spans[0].SpanId, "flow": tracesteps.Of(trace)},
	})
}
