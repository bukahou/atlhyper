package query

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/services/serviceidentity"
	"AtlHyper/atlhyper_master/services/tracesteps"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// fixtureDir 浏览器测试用的数据：由这里的代码算出来，页面照着后端真的会给的样子测
const fixtureDir = "../../../atlhyper_web/e2e/data/generated/"

// TestWebFixtures 核对网页测试用的数据还是现在的代码算出来的；规则改了之后用 UPDATE_WEB_FIXTURES=1 重写一遍
func TestWebFixtures(t *testing.T) {
	calm, trouble := fixtureViews(t, false), fixtureViews(t, true)
	trace := fixtureTrace()
	operations, latency, requests := fixtureOperations(t)
	sloPage, sloLine := fixtureSLO(t, true)
	sloCalm, sloCalmLine := fixtureSLO(t, false)
	for name, view := range map[string]any{
		"../../../src/mock/notify/outline": fixtureNotifyOutline(t),
		"machine-gauges":                   fixtureGauges(), "machine-rows": fixtureRows(t), "machine-volumes": fixtureVolumes(), "machine-programs": fixturePrograms(), "incident-programs": fixtureIncidentPrograms(),
		"slo-page": sloPage, "slo-line": sloLine, "slo-page-calm": sloCalm, "slo-line-calm": sloCalmLine,
		"trace-operations": operations, "operation-latency": latency, "operation-requests": requests,
		"directory": calm.directory, "map": calm.graph, "home-apps": homeAppsOf(t, calm), "home-apps-trouble": homeAppsOf(t, trouble), "services": calm.list, "services-trouble": trouble.list, "directory-trouble": trouble.directory, "map-trouble": trouble.graph,
		"trace": map[string]any{"traceId": trace.TraceId, "durationMs": trace.DurationMs, "serviceCount": 7, "spanCount": len(trace.Spans), "spans": trace.Spans, "hasError": false, "focusSpanId": trace.Spans[0].SpanId, "flow": tracesteps.Of(trace)},
	} {
		got, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, '\n')
		if os.Getenv("UPDATE_WEB_FIXTURES") != "" {
			if err := os.WriteFile(fixtureDir+name+".json", got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(fixtureDir + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s.json 不是现在的代码算出来的：确认改动没错之后用 UPDATE_WEB_FIXTURES=1 重写，再跑网页的测试", name)
		}
	}
}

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

func homeAppsOf(t *testing.T, f fixture) *model.HomeApps {
	t.Helper()
	out, err := (&HomeQuery{graph: homeStub{graph: f.graph}}).GetHomeApps(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type fixture struct {
	directory *model.ServiceDirectoryView
	graph     *model.ServiceMapView
	list      *model.ServiceListView
}

// fixtureViews 几种都有：同一个应用的正式与开发、没写环境的、只有一个服务的、二十多个服务的、两个应用里短名字相同的；
// trouble 时开发里有一个服务出问题、一个受牵连
func fixtureViews(t *testing.T, trouble bool) fixture {
	t.Helper()
	otel := &cluster.OTelSnapshot{APMTopology: &apm.Topology{}}
	svc := func(k8s, ns, name, env string, rps, p95 float64) string {
		id := apm.ServiceNodeID(ns, name, env)
		otel.APMServices = append(otel.APMServices, apm.APMService{Namespace: ns, K8sNamespace: k8s, Name: name, Environment: env, RPS: rps, P95Ms: p95, P50Ms: p95 / 3, P99Ms: p95 * 1.6, SpanCount: 900, SuccessRate: 1})
		otel.APMTopology.Nodes = append(otel.APMTopology.Nodes, apm.TopologyNode{Id: id, Namespace: ns, Name: name, Environment: env, Type: "service", RPS: rps, SuccessRate: 1, P95Ms: p95})
		return id
	}
	db := func(name string) string {
		otel.APMTopology.Nodes = append(otel.APMTopology.Nodes, apm.TopologyNode{Id: name, Name: name, Type: "database", RPS: 9, SuccessRate: 1, Status: "healthy"})
		return name
	}
	call := func(from, to string, rps, share float64) {
		otel.APMTopology.Edges = append(otel.APMTopology.Edges, apm.TopologyEdge{Source: from, Target: to, CallCount: int64(rps*900) + 1, RPS: rps, TimeSharePct: share})
	}
	mysql, redis := db("mysql:shop"), db("redis")
	p := map[string]string{}
	for _, x := range []struct {
		n        string
		rps, p95 float64
	}{{"gateway", 0.3, 208}, {"media", 0.8, 72}, {"library", 0.04, 2}, {"history", 0.03, 3}, {"favorite", 0.02, 2}} {
		p[x.n] = svc("shop", "shop", "shop-"+x.n, "production", x.rps, x.p95)
	}
	d := map[string]string{}
	for _, x := range []struct {
		n        string
		rps, p95 float64
	}{{"gateway", 3.4, 69}, {"auth", 2.9, 1}, {"user", 0.1, 50}, {"favorite", 0.8, 13}, {"library", 0.6, 13}, {"history", 1.4, 55}, {"media", 4, 41}} {
		d[x.n] = svc("shop-dev", "shop-dev", "shop-"+x.n+"-dev", "dev", x.rps, x.p95)
	}
	for _, x := range []string{"media", "library", "history", "favorite"} {
		call(p["gateway"], p[x], map[string]float64{"media": 0.8}[x]+0.02, 20)
		call(p[x], mysql, map[string]float64{"media": 0.8}[x]+0.03, 60)
	}
	call(p["media"], redis, 0.1, 4)
	for _, x := range []struct {
		n   string
		rps float64
	}{{"auth", 2.9}, {"user", 0.1}, {"favorite", 0.8}, {"library", 0.6}, {"history", 1.4}, {"media", 3.6}} {
		call(d["gateway"], d[x.n], x.rps, x.rps*9)
		if x.n != "auth" {
			call(d[x.n], mysql, x.rps*1.2, 55)
		}
	}
	call(d["user"], redis, 0.1, 8)
	call(d["library"], d["media"], 0.4, 30)
	bots := svc("bots", "bots", "bots-server", "", 1.2, 320)
	call(bots, p["gateway"], 0.05, 40)
	call(bots, db("postgresql:bots"), 0.9, 30)
	svc("petstore", "samples", "petstore", "dev", 0.6, 15)
	svc("ops-next", "ops-next", "ops-controller", "next", 0.5, 85)
	for _, app := range []string{"billing", "desk"} {
		a, w := svc(app, app, app+"-api", "production", 5, 30), svc(app, app, app+"-worker", "production", 2, 400)
		call(a, w, 2, 50)
		call(w, db("postgresql:"+app), 6, 70)
	}
	front := svc("mall", "mall", "mall-storefront", "prod", 60, 140)
	names := []string{"cart", "catalog", "search", "pricing", "inventory", "orders", "payments", "shipping", "returns", "reviews", "ratings", "profile", "loyalty", "coupons", "gifts", "recommend", "email", "sms", "tax", "fraud", "currency", "images", "geo"}
	for i, n := range names {
		id := svc("mall", "mall", "mall-"+n, "prod", 40-float64(i)*1.6, 20+float64(i*7%50))
		call(front, id, 38-float64(i)*1.5, 4)
		if i%4 == 0 {
			call(id, db("mysql:"+n), 20, 50)
		}
	}
	otel.SLOIngress = []slo.IngressSLO{{ServiceKey: "shop/shop-gateway", RPS: 0.3}, {ServiceKey: "shop-dev/shop-gateway", RPS: 3.3}, {ServiceKey: "mall/mall-storefront", RPS: 60}}
	snap := &cluster.ClusterSnapshot{OTel: otel, FetchedAt: time.Date(2026, 12, 4, 11, 0, 0, 0, time.UTC),
		Routes: []cluster.HostRoute{{Host: "api.shop.example.com", Backends: []string{"shop/shop-gateway"}}, {Host: "api-dev.shop.example.com", Backends: []string{"shop-dev/shop-gateway-dev"}}, {Host: "mall.example.com", Backends: []string{"mall/mall-storefront"}}}}
	for _, x := range [][2]string{{"shop", "shop-web"}, {"shop", "shop-admin"}, {"shop-dev", "shop-web"}, {"argocd", "argocd-server"}} {
		s := cluster.Service{Selector: map[string]string{"app": x[1]}}
		s.Summary.Namespace, s.Summary.Name = x[0], x[1]
		snap.Services = append(snap.Services, s)
	}
	c := serviceidentity.NewColors(noColorStore{})
	_ = c.Load(t.Context())
	c.EnrichSnapshot("c1", snap)
	var incidents []*aiops.Incident
	if trouble {
		incidents = []*aiops.Incident{{ID: "inc-9", RootCause: aiops.ServiceKey("shop-dev", "shop-history-dev", "dev")}}
	}
	eng := fixtureEngine{incidentsEngine: incidentsEngine{list: incidents}}
	for _, a := range otel.APMServices {
		eng.healthy = append(eng.healthy, &aiops.EntityRisk{EntityKey: aiops.ServiceKey(a.Namespace, a.Name, a.Environment), EntityType: "service", RiskLevel: "healthy"})
	}
	q := NewServicesQuery(&snapStore{snap: snap}, eng)
	q.colors = c
	var out fixture
	var err error
	if out.directory, err = q.GetServiceDirectory(t.Context(), "c1"); err != nil {
		t.Fatal(err)
	}
	if out.graph, err = q.GetServiceMap(t.Context(), "c1", nil); err != nil {
		t.Fatal(err)
	}
	if out.list, err = q.ListServiceRows(t.Context(), "c1", nil, apm.ServiceScope{}); err != nil {
		t.Fatal(err)
	}
	return out
}

type noColorStore struct{}

func (noColorStore) List(context.Context) ([]database.ServiceColor, error) { return nil, nil }
func (noColorStore) Upsert(context.Context, []database.ServiceColor) error { return nil }
func (noColorStore) Delete(context.Context, []database.ServiceColor) error { return nil }

type fixtureEngine struct {
	incidentsEngine
	healthy []*aiops.EntityRisk
}

func (e fixtureEngine) GetEntityRisks(string, string, int) []*aiops.EntityRisk {
	if len(e.list) == 0 {
		return e.healthy
	}
	return append(slices.Clone(e.healthy), &aiops.EntityRisk{EntityKey: aiops.ServiceKey("shop-dev", "shop-history-dev", "dev"), EntityType: "service", RiskLevel: "high", RFinal: 80, Signals: []aiops.RiskSignal{{Metric: aiops.SignalAPMErrors}}},
		&aiops.EntityRisk{EntityKey: aiops.ServiceKey("shop-dev", "shop-library-dev", "dev"), EntityType: "service", RiskLevel: "medium", RFinal: 40})
}
func (fixtureEngine) GetBaseline(string, string) *aiops.EntityBaseline { return nil }
func (fixtureEngine) GetGraph(string) *aiops.DependencyGraph           { return nil }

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
