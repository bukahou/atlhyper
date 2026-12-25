package callgraph

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// snapshotWith 快照：shop 与 pay 两个命名空间里各有一个叫 checkout 的 Service；shop/checkout 在链路里见过
func snapshotWith() *cluster.ClusterSnapshot {
	now := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	return &cluster.ClusterSnapshot{
		FetchedAt: now,
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}},
			{Summary: cluster.ServiceSummary{Namespace: "pay", Name: "checkout"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "mailer"}},
		},
		OTel: &cluster.OTelSnapshot{
			APMServices:      []apm.APMService{{Name: "gateway", Namespace: "shop"}, {Name: "gateway", Namespace: "pay"}},
			ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "checkout", LastSeen: now.Add(-time.Hour)}},
		},
	}
}

func topoWith(callerSide bool, callers []apm.CallerEdge, joins ...apm.TopologyEdge) *apm.Topology {
	return &apm.Topology{
		Nodes: []apm.TopologyNode{
			{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service"},
			{Id: "pay/gateway", Name: "gateway", Namespace: "pay", Type: "service"},
			{Id: "shop/checkout", Name: "checkout", Namespace: "shop", Type: "service"},
			{Id: "postgresql:orders", Name: "postgresql:orders", Type: "database"},
		},
		Edges:       joins,
		CallerEdges: callers,
		CallerSide:  callerSide,
	}
}

func edgeOf(t *testing.T, g *Graph, source, target string) Edge {
	t.Helper()
	for _, e := range g.Edges {
		if e.Source == source && e.Target == target {
			return e
		}
	}
	t.Fatalf("没有 %s → %s：%+v", source, target, g.Edges)
	return Edge{}
}

// 被调方没起来（没有它的段，也就没有 JOIN 出来的边）：调用方记的失败照样进分母，判成请求没到被调方
func TestCallerEdges_CalleeDownCountsFailures(t *testing.T) {
	g := Build(snapshotWith(), topoWith(true, []apm.CallerEdge{
		{Namespace: "shop", Service: "gateway", PeerHost: "checkout", PeerPort: "8080", Calls: 100, Errors: 40, RPS: 1, P95Ms: 3000, DurationNs: 1e11, TimeSharePct: 20},
	}))
	e := edgeOf(t, g, "shop/gateway", "shop/checkout")
	if e.Basis != model.CallBasisCaller || e.ErrorRate != 0.4 || e.Calls != 100 || e.P95Ms != 3000 || e.AvgMs != 1000 {
		t.Errorf("调用方的数：%+v", e)
	}
	if e.Callee == nil || e.Callee.Calls != 0 {
		t.Errorf("被调方有链路数据、这段时间一次都没记到：%+v", e.Callee)
	}
	if e.Mismatch != model.CallMismatchNotReached {
		t.Errorf("mismatch = %q", e.Mismatch)
	}
}

// 被调方处理完了、回包没回来：被调方记的都成功且很快，调用方超时 ⇒ response_lost；两边的数都在
func TestCallerEdges_ResponseLostMismatch(t *testing.T) {
	g := Build(snapshotWith(), topoWith(true,
		[]apm.CallerEdge{{Namespace: "shop", Service: "gateway", PeerHost: "checkout.shop.svc.cluster.local", Calls: 100, Errors: 30, RPS: 1, P95Ms: 10004, DurationNs: 3e11}},
		apm.TopologyEdge{Source: "shop/gateway", Target: "shop/checkout", CallCount: 98, RPS: 0.98, P95Ms: 27.1, ErrorRate: 0},
	))
	e := edgeOf(t, g, "shop/gateway", "shop/checkout")
	if e.Callee == nil || e.Callee.Calls != 98 || e.Callee.P95Ms != 27.1 || e.Callee.ErrorRate != 0 {
		t.Errorf("被调方的数：%+v", e.Callee)
	}
	if e.Mismatch != model.CallMismatchResponseLost || e.P95Ms != 10004 || e.ErrorRate != 0.3 {
		t.Errorf("%+v", e)
	}
	if len(g.Edges) != 1 {
		t.Errorf("JOIN 出来的同一条边不另列：%+v", g.Edges)
	}
}

// 对照：两边一致（被调方自己也记了这些失败）⇒ 不出说明；失败不到门槛 ⇒ 不出说明
func TestCallerEdges_AgreeNoMismatch(t *testing.T) {
	g := Build(snapshotWith(), topoWith(true,
		[]apm.CallerEdge{{Namespace: "shop", Service: "gateway", PeerHost: "checkout", Calls: 100, Errors: 20}},
		apm.TopologyEdge{Source: "shop/gateway", Target: "shop/checkout", CallCount: 100, ErrorRate: 0.2},
	))
	if e := edgeOf(t, g, "shop/gateway", "shop/checkout"); e.Mismatch != "" || e.Basis != model.CallBasisCaller {
		t.Errorf("两边一致：%+v", e)
	}
	g = Build(snapshotWith(), topoWith(true, []apm.CallerEdge{{Namespace: "shop", Service: "gateway", PeerHost: "checkout", Calls: 100, Errors: 4}}))
	if e := edgeOf(t, g, "shop/gateway", "shop/checkout"); e.Mismatch != "" {
		t.Errorf("失败不到门槛：%+v", e)
	}
}

// 调用很多、只失败零星几次（一周 6 万次里 6 次）：两边对不上也不算有问题，不出说明、线照正常画；到 1% 才算
func TestCallerEdges_RareFailuresAreNotAProblem(t *testing.T) {
	cases := []struct {
		name          string
		calls, errors int64
		mismatch      string
		tone          model.Tone
	}{
		{"0.01%", 60000, 6, "", model.ToneOK},
		{"差一点到 1%", 600, 5, "", model.ToneOK},
		{"正好 1%", 500, 5, model.CallMismatchResponseLost, model.ToneCrit},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := Build(snapshotWith(), topoWith(true,
				[]apm.CallerEdge{{Namespace: "shop", Service: "gateway", PeerHost: "checkout", Calls: c.calls, Errors: c.errors}},
				apm.TopologyEdge{Source: "shop/gateway", Target: "shop/checkout", CallCount: c.calls, ErrorRate: 0},
			))
			if e := edgeOf(t, g, "shop/gateway", "shop/checkout"); e.Mismatch != c.mismatch || e.Tone() != c.tone {
				t.Errorf("mismatch = %q，tone = %q", e.Mismatch, e.Tone())
			}
		})
	}
}

// 对照：旧版 Agent（没有调用一侧的聚合）⇒ 依据是被调方，数取 JOIN 的边，没有另一格
func TestCallerEdges_OldAgentBasisCallee(t *testing.T) {
	g := Build(snapshotWith(), topoWith(false, nil,
		apm.TopologyEdge{Source: "shop/gateway", Target: "shop/checkout", CallCount: 98, RPS: 0.98, AvgMs: 20, P95Ms: 27.1, ErrorRate: 0.01, TimeSharePct: 5},
		apm.TopologyEdge{Source: "shop/gateway", Target: "postgresql:orders", CallCount: 10, ErrorRate: 0},
	))
	e := edgeOf(t, g, "shop/gateway", "shop/checkout")
	if e.Basis != model.CallBasisCallee || e.Callee != nil || e.Mismatch != "" || e.ErrorRate != 0.01 || e.P95Ms != 27.1 || e.TimeSharePct != 5 {
		t.Errorf("旧版 Agent：%+v", e)
	}
	if g.CallerSide {
		t.Error("旧版 Agent 不能标成取到了调用一侧")
	}
	// 服务调数据库本来就按调用一侧的段算
	if db := edgeOf(t, g, "shop/gateway", "postgresql:orders"); db.Basis != model.CallBasisCaller || db.Kind != "database" || db.Callee != nil {
		t.Errorf("数据库：%+v", db)
	}
}

// 认不出的对端不猜：快照里没有的 Service、外部主机、IP、没写对端的，按调用方计数，不成边
func TestCallerEdges_UnresolvedCounted(t *testing.T) {
	g := Build(snapshotWith(), topoWith(true, []apm.CallerEdge{
		{Namespace: "shop", Service: "gateway", PeerHost: "inventory.shop", Calls: 10, Errors: 1},
		{Namespace: "shop", Service: "gateway", PeerHost: "api.example.com", PeerPort: "443", Calls: 20, Errors: 2},
		{Namespace: "shop", Service: "gateway", PeerHost: "api.example.com", PeerPort: "80", Calls: 5},
		{Namespace: "shop", Service: "gateway", PeerHost: "10.0.0.7", Calls: 3},
		{Namespace: "shop", Service: "gateway", Calls: 2},
	}))
	if len(g.Edges) != 0 {
		t.Errorf("认不出的不成边：%+v", g.Edges)
	}
	if u := g.Unresolved["shop/gateway"]; u.Peers != 4 || u.Calls != 40 || u.Errors != 3 {
		t.Errorf("认不出的计数：%+v", u)
	}
}

// 同名不同命名空间的两个服务不合并：调用方与被调方都带命名空间
func TestCallerEdges_SameNameDifferentNamespace(t *testing.T) {
	g := Build(snapshotWith(), topoWith(true, []apm.CallerEdge{
		{Namespace: "shop", Service: "gateway", PeerHost: "checkout", Calls: 10, Errors: 0},
		{Namespace: "pay", Service: "gateway", PeerHost: "checkout", Calls: 30, Errors: 9},
	}))
	shop, pay := edgeOf(t, g, "shop/gateway", "shop/checkout"), edgeOf(t, g, "pay/gateway", "pay/checkout")
	if shop.Calls != 10 || pay.Calls != 30 || pay.ErrorRate != 0.3 || shop.ErrorRate != 0 {
		t.Errorf("shop %+v\npay %+v", shop, pay)
	}
	if pay.Callee != nil {
		t.Errorf("pay/checkout 没有链路数据，没有可对照的被调方记录：%+v", pay.Callee)
	}
	if len(g.Edges) != 2 {
		t.Errorf("%+v", g.Edges)
	}
}

// 几种写法指向同一个 Service：次数、失败、时长、时间占比相加，P95 取最大的
func TestCallerEdges_MergeRowsSameTarget(t *testing.T) {
	g := Build(snapshotWith(), topoWith(true, []apm.CallerEdge{
		{Namespace: "shop", Service: "gateway", PeerHost: "checkout", Calls: 60, Errors: 3, RPS: 0.6, P95Ms: 40, DurationNs: 6e9, TimeSharePct: 30},
		{Namespace: "shop", Service: "gateway", PeerHost: "checkout.shop.svc.cluster.local", PeerPort: "8080", Calls: 40, Errors: 7, RPS: 0.4, P95Ms: 900, DurationNs: 4e9, TimeSharePct: 80},
	}))
	e := edgeOf(t, g, "shop/gateway", "shop/checkout")
	if e.Calls != 100 || e.ErrorRate != 0.1 || e.P95Ms != 900 || e.AvgMs != 100 || e.RPS != 1 || e.TimeSharePct != 100 {
		t.Errorf("%+v", e)
	}
}

// 新版 Agent、但调用方没有带对端的出站段（只有 JOIN 出来的边）：这条照旧按被调方算
func TestCallerEdges_JoinOnlyEdgeKeepsCalleeBasis(t *testing.T) {
	g := Build(snapshotWith(), topoWith(true, nil,
		apm.TopologyEdge{Source: "shop/gateway", Target: "shop/checkout", CallCount: 50, ErrorRate: 0.02},
	))
	if e := edgeOf(t, g, "shop/gateway", "shop/checkout"); e.Basis != model.CallBasisCallee || e.Callee != nil {
		t.Errorf("%+v", e)
	}
	if !g.CallerSide {
		t.Error("CallerSide 照 Agent 给的")
	}
}

// 按格的历史：调用一侧解析后合并（每格相加、P95 取最大），同一条 JOIN 边不另列；被调方没起来的那条照样在；
// 旧版 Agent 照旧只有 JOIN 的边
func TestSeries_CallerPreferred(t *testing.T) {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	join := apm.EdgeTimeSeries{Source: "shop/gateway", Target: "shop/checkout", Kind: "service", Calls: 9, Points: []apm.EdgePoint{{At: at, Calls: 9, P95Ms: 27}}}
	db := apm.EdgeTimeSeries{Source: "shop/gateway", Target: "postgresql:orders", Kind: "database", Calls: 3, Points: []apm.EdgePoint{{At: at, Calls: 3, P95Ms: 2}}}
	s := &apm.EdgeSeries{
		Edges:      []apm.EdgeTimeSeries{join, db},
		CallerSide: true,
		Callers: []apm.CallerEdgeSeries{
			{Namespace: "shop", Service: "gateway", PeerHost: "checkout", Calls: 10, Points: []apm.EdgePoint{{At: at, Calls: 10, Errors: 4, P95Ms: 10004}}},
			{Namespace: "shop", Service: "gateway", PeerHost: "checkout.shop.svc.cluster.local", PeerPort: "8080", Calls: 5,
				Points: []apm.EdgePoint{{At: at, Calls: 2, Errors: 1, P95Ms: 40}, {At: at.Add(time.Minute), Calls: 3, Errors: 3, P95Ms: 10002}}},
			{Namespace: "shop", Service: "gateway", PeerHost: "api.example.com", Calls: 7, Points: []apm.EdgePoint{{At: at, Calls: 7}}},
		},
	}
	got := Series(snapshotWith(), s)
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	var svc *apm.EdgeTimeSeries
	for i := range got {
		if got[i].Target == "shop/checkout" {
			svc = &got[i]
		}
	}
	if svc == nil || svc.Calls != 15 || len(svc.Points) != 2 || svc.Points[0].Calls != 12 || svc.Points[0].Errors != 5 || svc.Points[0].P95Ms != 10004 || svc.Points[1].Calls != 3 {
		t.Errorf("调用一侧合并：%+v", svc)
	}
	s.CallerSide = false
	if got := Series(snapshotWith(), s); len(got) != 2 || got[0].Points[0].P95Ms != 27 {
		t.Errorf("旧版 Agent：%+v", got)
	}
}

// 最慢的一次：数据库的边照带；同一个被调方的几种写法合并时取最大的
func TestBuild_KeepsSlowestCall(t *testing.T) {
	topo := &apm.Topology{CallerSide: true, CallerK8s: true,
		Nodes: []apm.TopologyNode{{Id: "shop/auth", Name: "auth", Namespace: "shop", Type: KindService}, {Id: "mysql:shop", Name: "mysql:shop", Type: KindDatabase}},
		Edges: []apm.TopologyEdge{{Source: "shop/auth", Target: "mysql:shop", CallCount: 40, AvgMs: 12, P95Ms: 31, MaxMs: 878}}}
	g := Build(nil, topo)
	if len(g.Edges) != 1 || g.Edges[0].MaxMs != 878 {
		t.Errorf("%+v", g.Edges)
	}
	a := &callerAgg{slowest: 40}
	if e := a.edge(); e.MaxMs != 40 {
		t.Errorf("%+v", e)
	}
}
