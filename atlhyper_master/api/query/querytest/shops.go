package querytest

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/services/servicenaming"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/slo"
)

type noColorStore struct{}

func (noColorStore) List(context.Context) ([]database.ServiceColor, error) { return nil, nil }

func (noColorStore) Upsert(context.Context, []database.ServiceColor) error { return nil }

func (noColorStore) Delete(context.Context, []database.ServiceColor) error { return nil }

type fixtureEngine struct {
	IncidentsEngine
	healthy []*aiops.EntityRisk
}

func (e fixtureEngine) GetEntityRisks(string, string, int) []*aiops.EntityRisk {
	if len(e.List) == 0 {
		return e.healthy
	}
	return append(slices.Clone(e.healthy), &aiops.EntityRisk{EntityKey: aiops.ServiceKey("shop-dev", "shop-history-dev", "dev"), EntityType: "service", RiskLevel: "high", RFinal: 80, Signals: []aiops.RiskSignal{{Metric: aiops.SignalAPMErrors}}},
		&aiops.EntityRisk{EntityKey: aiops.ServiceKey("shop-dev", "shop-library-dev", "dev"), EntityType: "service", RiskLevel: "medium", RFinal: 40})
}

func (fixtureEngine) GetBaseline(string, string) *aiops.EntityBaseline { return nil }

func (fixtureEngine) GetGraph(string) *aiops.DependencyGraph { return nil }

// Shops 一份样例快照与配它的风险引擎、服务颜色，几种都有：同一个应用的正式与开发、没写环境的、只有一个服务的、二十多个服务的、两个应用里短名字相同的；
// trouble 时开发里有一个服务出问题、一个受牵连
func Shops(t *testing.T, trouble bool) (*cluster.ClusterSnapshot, aiops.Engine, *servicenaming.Colors) {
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
	c := servicenaming.NewColors(noColorStore{})
	_ = c.Load(t.Context())
	c.EnrichSnapshot("c1", snap)
	var incidents []*aiops.Incident
	if trouble {
		incidents = []*aiops.Incident{{ID: "inc-9", RootCause: aiops.ServiceKey("shop-dev", "shop-history-dev", "dev")}}
	}
	eng := fixtureEngine{IncidentsEngine: IncidentsEngine{List: incidents}}
	for _, a := range otel.APMServices {
		eng.healthy = append(eng.healthy, &aiops.EntityRisk{EntityKey: aiops.ServiceKey(a.Namespace, a.Name, a.Environment), EntityType: "service", RiskLevel: "healthy"})
	}
	return snap, eng, c
}
