package chain

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 服务成员调用的下游各一行（成员自己不算、同一下游取调用最多的调用方），画调用的 P95；排在服务之后、Pod 之前
func TestBuild_DependencyLanes(t *testing.T) {
	svc, other, node := member("shop", "service", "checkout"), member("shop", "service", "cart"), member("", "node", "worker-1")
	detail := detailOf(node.EntityKey, svc, other, node)
	snap := snapWithSeries()
	snap.OTel.APMTopology = &apm.Topology{
		Nodes: []apm.TopologyNode{{Id: "shop/checkout", Type: "service"}, {Id: "shop/cart", Type: "service"},
			{Id: "shop/payment", Type: "service"}, {Id: "postgresql:orders", Type: "database"}},
		Edges: []apm.TopologyEdge{
			{Source: "shop/checkout", Target: "postgresql:orders", CallCount: 900, RPS: 1, P95Ms: 40, ErrorRate: 0.02},
			{Source: "shop/cart", Target: "postgresql:orders", CallCount: 100},
			{Source: "shop/checkout", Target: "shop/payment", CallCount: 300},
			{Source: "shop/checkout", Target: "shop/cart", CallCount: 500},    // 下游本身是成员：不另画
			{Source: "other/x", Target: "postgresql:billing", CallCount: 999}, // 调用方不是成员
		},
	}
	c := Build(context.Background(), detail, nil, snap, nil, t0.Add(time.Hour))
	var types []string
	for _, l := range c.Lanes {
		types = append(types, l.Type)
	}
	if len(c.Lanes) != 5 || types[2] != "dependency" || types[3] != "dependency" || types[4] != "node" {
		t.Fatalf("行：%v", types)
	}
	orders, pay := lane(c, "postgresql:orders"), lane(c, "payment")
	if orders == nil || orders.Via != "shop/checkout" || orders.Entity.Kind != "database" || orders.Entity.Key != "_cluster/database/postgresql:orders" {
		t.Fatalf("数据库那行：%+v", orders)
	}
	// 曲线不取快照：等 WithHistory 按事件的时间轴另取
	if orders.Metric != nil || orders.Status != "unavailable" || orders.Reason != model.ChainReasonNoHistory || orders.OnsetIndex != nil {
		t.Errorf("数据库那行等着另取：%+v", orders)
	}
	if pay == nil || pay.Status != "unavailable" || pay.Reason != model.ChainReasonNoHistory || pay.Entity.Key != "shop/service/payment" {
		t.Errorf("服务那行等着另取：%+v", pay)
	}

	ev := Evidence(orders, snap, model.ChainWindow{})
	if ev.Why == nil || ev.Why.Phrase.Code != phrases.CodeWhyDependency || len(ev.Sections) != 1 || ev.Sections[0].Title.Params["via"] != "checkout" {
		t.Errorf("依赖行的证据：%+v", ev)
	}
}

// 依赖行读合成的调用边：被调方这段时间没有自己的段（没起来）时，调用方记的出站段照样给它一行；
// 证据以调用方的数为主（错误率标出问题），被调方没有记到、请求可能没到被调方各一行。
// 按事件时间轴另取的曲线同样以调用方记的为准（快照用来解析对端）
func TestDependency_CallerSideCalleeDown(t *testing.T) {
	gw := member("shop", "service", "gateway")
	detail := detailOf(gw.EntityKey, gw)
	snap := snapWithSeries()
	snap.FetchedAt = t0.Add(time.Hour)
	snap.Services = []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}}}
	snap.OTel.ServiceWorkloads = []apm.ServiceWorkload{{Namespace: "shop", Service: "checkout", LastSeen: t0}}
	snap.OTel.APMTopology = &apm.Topology{
		Nodes:       []apm.TopologyNode{{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service"}},
		CallerSide:  true,
		CallerEdges: []apm.CallerEdge{{Namespace: "shop", Service: "gateway", PeerHost: "checkout", Calls: 40, Errors: 40, RPS: 0.4, P95Ms: 10004}},
	}
	c := Build(context.Background(), detail, nil, snap, nil, t0.Add(time.Hour))
	dep := lane(c, "checkout")
	if dep == nil || dep.Type != "dependency" || dep.Via != "shop/gateway" || dep.Entity.Key != "shop/service/checkout" {
		t.Fatalf("被调方没起来也有一行：%+v", c.Lanes)
	}
	ev := Evidence(dep, snap, model.ChainWindow{})
	if len(ev.Sections) != 1 {
		t.Fatalf("证据：%+v", ev)
	}
	labels := map[string]model.EvidenceRow{}
	for _, r := range ev.Sections[0].Rows {
		labels[r.Label.Code] = r
	}
	if r := labels[phrases.CodeKVErrorRate]; r.Value == nil || *r.Value != 100 || r.Tone != model.ToneCrit {
		t.Errorf("错误率按调用方记的、标出问题：%+v", r)
	}
	if _, ok := labels[phrases.CodeEvidenceCalleeNoRecord]; !ok {
		t.Errorf("被调方没有记到：%+v", ev.Sections[0].Rows)
	}
	if r, ok := labels[phrases.CodeEvidenceCallNotReached]; !ok || r.Tone != model.ToneWarn {
		t.Errorf("请求可能没到被调方：%+v", ev.Sections[0].Rows)
	}

	h := &fakeHistory{callers: []apm.CallerEdgeSeries{{Namespace: "shop", Service: "gateway", PeerHost: "checkout.shop.svc.cluster.local", Calls: 40,
		Points: []apm.EdgePoint{{At: t0.Add(time.Minute), Calls: 40, Errors: 40, P95Ms: 10004}}}}}
	WithHistory(context.Background(), c, detail, h, snap, t0.Add(time.Hour))
	dep = lane(c, "checkout")
	if dep == nil || dep.Status != "ok" || dep.Metric == nil || dep.Metric.Key != model.ChainMetricDependencyP95 {
		t.Fatalf("按事件时间轴另取的一行：%+v", dep)
	}
}

// 对照：两边一致时不出说明，错误率不标出问题；旧版 Agent 写明按被调方记录算
func TestDependency_EvidenceAgreeAndOldAgent(t *testing.T) {
	gw := member("shop", "service", "gateway")
	snap := snapWithSeries()
	snap.OTel.APMTopology = &apm.Topology{
		Nodes:       []apm.TopologyNode{{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service"}, {Id: "shop/checkout", Name: "checkout", Namespace: "shop", Type: "service"}},
		Edges:       []apm.TopologyEdge{{Source: "shop/gateway", Target: "shop/checkout", CallCount: 100, P95Ms: 20}},
		CallerSide:  true,
		CallerEdges: []apm.CallerEdge{{Namespace: "shop", Service: "gateway", PeerHost: "checkout", Calls: 100, P95Ms: 25}},
	}
	snap.Services = []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}}}
	c := Build(context.Background(), detailOf(gw.EntityKey, gw), nil, snap, nil, t0.Add(time.Hour))
	codes := func() map[string]model.Tone {
		out := map[string]model.Tone{}
		for _, r := range Evidence(lane(c, "checkout"), snap, model.ChainWindow{}).Sections[0].Rows {
			out[r.Label.Code] = r.Tone
		}
		return out
	}
	got := codes()
	if got[phrases.CodeKVErrorRate] != model.ToneOK || len(got) != 5 {
		t.Errorf("两边一致：%v", got)
	}
	snap.OTel.APMTopology.CallerSide, snap.OTel.APMTopology.CallerEdges = false, nil
	if got := codes(); got[phrases.CodeEvidenceCallBasisCallee] == "" || len(got) != 4 {
		t.Errorf("旧版 Agent：%v", got)
	}
}
