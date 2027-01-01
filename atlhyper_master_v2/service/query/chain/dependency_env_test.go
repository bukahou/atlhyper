package chain

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
)

// envMember 带环境的服务成员（键带环境，名字是服务名本身）
func envMember(ns, name, env string) aiops.IncidentMember {
	return aiops.IncidentMember{EntityKey: aiops.ServiceKey(ns, name, env), EntityType: "service", Namespace: ns, Name: name}
}

// 按事件时间轴另取的依赖行：名字与环境分开给（名字不带 '@'），via 给显示用的名字与环境，实体键带环境；
// 同一个下游一条边带环境、一条不带（旧版记录），并成一行，两段的点都在
func TestHistory_DependencyLanesNamedWithEnvironment(t *testing.T) {
	gw := envMember("shop", "gateway", "prod")
	d, now := oldIncident(gw)
	h := &fakeHistory{
		edges: []apm.EdgeTimeSeries{
			{Source: "shop/gateway@prod", Target: "shop/checkout@prod", Kind: "service", Calls: 40, Points: []apm.EdgePoint{{At: t0.Add(2 * time.Minute), Calls: 4, P95Ms: 300}}},
			{Source: "shop/gateway@prod", Target: "shop/checkout", Kind: "service", Calls: 10, Points: []apm.EdgePoint{{At: t0.Add(time.Minute), Calls: 1, P95Ms: 200}}},
			{Source: "shop/gateway@prod", Target: "mysql:orders", Kind: "database", Calls: 5},
		},
	}
	c := Build(context.Background(), d, nil, recentSnap(now), nil, now)
	WithHistory(context.Background(), c, d, h, nil, now)

	var deps []string
	for _, l := range c.Lanes {
		if l.Type == "dependency" {
			deps = append(deps, l.Entity.Key)
		}
	}
	if len(deps) != 2 {
		t.Fatalf("同一个下游带环境与不带环境的边并成一行：%v", deps)
	}
	co := lane(c, "checkout")
	if co == nil {
		t.Fatalf("下游名字不带 '@'：%v", deps)
	}
	if co.Entity.Environment != "prod" || co.Entity.Key != aiops.ServiceKey("shop", "checkout", "prod") {
		t.Errorf("下游的环境与实体键：%+v", co.Entity)
	}
	if co.ViaName != "gateway" || co.ViaEnvironment != "prod" || co.Via != "shop/gateway@prod" {
		t.Errorf("via 的显示名与环境：%q %q %q", co.ViaName, co.ViaEnvironment, co.Via)
	}
	if co.Values[9] == nil || *co.Values[9] != 200 || co.Values[10] == nil || *co.Values[10] != 300 {
		t.Errorf("两条边的点都在：%v", co.Values)
	}
	if g := lane(c, "gateway"); g == nil || g.Entity.Environment != "prod" {
		t.Errorf("成员一行也给环境：%+v", g)
	}
}

// 不带环境的边（没报环境的服务、旧版 Agent）：名字与以前一样，环境为空，实体键与以前一样（阳性对照）
func TestHistory_DependencyLanesWithoutEnvironmentUnchanged(t *testing.T) {
	gw := member("shop", "service", "gateway")
	d, now := oldIncident(gw)
	h := &fakeHistory{edges: []apm.EdgeTimeSeries{
		{Source: "shop/gateway", Target: "shop/checkout", Kind: "service", Calls: 10, Points: []apm.EdgePoint{{At: t0.Add(time.Minute), Calls: 1, P95Ms: 200}}},
	}}
	c := Build(context.Background(), d, nil, recentSnap(now), nil, now)
	WithHistory(context.Background(), c, d, h, nil, now)
	co := lane(c, "checkout")
	if co == nil || co.Entity.Key != "shop/service/checkout" || co.Entity.Environment != "" || co.ViaName != "gateway" || co.ViaEnvironment != "" {
		t.Fatalf("没报环境的下游：%+v", co)
	}
}

// 同一个下游几个环境都有带环境的边、另有一条不带环境的：认不准并到哪个，不带环境的单独一行
func TestHistory_DependencyLanesAmbiguousLegacyEdgeKeptApart(t *testing.T) {
	gw := member("shop", "service", "gateway")
	d, now := oldIncident(gw)
	h := &fakeHistory{edges: []apm.EdgeTimeSeries{
		{Source: "shop/gateway", Target: "shop/checkout@prod", Kind: "service", Calls: 30},
		{Source: "shop/gateway", Target: "shop/checkout@dev", Kind: "service", Calls: 20},
		{Source: "shop/gateway", Target: "shop/checkout", Kind: "service", Calls: 10},
	}}
	c := Build(context.Background(), d, nil, recentSnap(now), nil, now)
	WithHistory(context.Background(), c, d, h, nil, now)
	keys := map[string]bool{}
	for _, l := range c.Lanes {
		if l.Type == "dependency" {
			keys[l.Entity.Key] = true
		}
	}
	if len(keys) != 3 || !keys[aiops.ServiceKey("shop", "checkout", "prod")] || !keys[aiops.ServiceKey("shop", "checkout", "dev")] || !keys["shop/service/checkout"] {
		t.Fatalf("几个环境时不带环境的那条不并：%v", keys)
	}
}

// 按快照里现在的调用关系列出的依赖行：实体键带环境，名字不带；证据的标题按显示名，并找得到那条调用
func TestBuild_DependencyLaneEnvironmentFromSnapshot(t *testing.T) {
	gw := envMember("shop", "gateway", "prod")
	detail := detailOf(gw.EntityKey, gw)
	snap := snapWithSeries()
	snap.OTel.APMTopology = &apm.Topology{
		Nodes: []apm.TopologyNode{
			{Id: "shop/gateway@prod", Type: "service", Namespace: "shop", Name: "gateway", Environment: "prod"},
			{Id: "shop/checkout@prod", Type: "service", Namespace: "shop", Name: "checkout", Environment: "prod"},
		},
		Edges: []apm.TopologyEdge{{Source: "shop/gateway@prod", Target: "shop/checkout@prod", CallCount: 300, RPS: 1, P95Ms: 40}},
	}
	c := Build(context.Background(), detail, nil, snap, nil, t0.Add(time.Hour))
	co := lane(c, "checkout")
	if co == nil || co.Type != "dependency" {
		t.Fatalf("依赖行：%+v", c.Lanes)
	}
	if co.Entity.Key != aiops.ServiceKey("shop", "checkout", "prod") || co.Entity.Environment != "prod" || co.ViaName != "gateway" || co.ViaEnvironment != "prod" {
		t.Errorf("依赖行的键、环境、via：%+v via=%q/%q", co.Entity, co.ViaName, co.ViaEnvironment)
	}
	ev := Evidence(co, snap, c.Window)
	if len(ev.Sections) != 1 || ev.Sections[0].Title.Params["via"] != "gateway" || ev.Sections[0].Title.Params["viaEnv"] != "prod" {
		t.Errorf("证据的标题按显示名：%+v", ev.Sections)
	}
}
