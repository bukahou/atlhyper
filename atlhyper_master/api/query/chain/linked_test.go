package chain

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// linkedChain 源头那一起（节点上的 Pod 是成员）排好本事件的行
func linkedChain(d *aiops.IncidentDetail) *model.IncidentChain {
	return Build(context.Background(), d, nil, nil, nil, t0.Add(time.Hour))
}

func impactedRef(i int, started time.Time) aiops.IncidentLinkRef {
	return aiops.IncidentLinkRef{IncidentID: fmt.Sprintf("inc-%02d", i), State: aiops.StateIncident, Severity: "high",
		StartedAt: started, Onset: started, RootCause: fmt.Sprintf("shop/pod/web-%02d", i)}
}

func roles(c *model.IncidentChain) []string {
	out := []string{}
	for _, l := range c.Lanes {
		out = append(out, l.Role+":"+l.Entity.Name)
	}
	return out
}

// 源头页：本事件的行之后，受影响的事件一起一行（按开始先后，最多 8 行，其余合成「另有 N 起」），再是被连带的对象
func TestWithLinked_RootListsImpactedAndAffected(t *testing.T) {
	d := detailOf("_cluster/node/node-a", member("", "node", "node-a"))
	for i := 0; i < 10; i++ { // 开始时刻倒着给，看排序
		d.Impacted = append(d.Impacted, impactedRef(i, t0.Add(time.Duration(10-i)*time.Second)))
	}
	pct := 4.4
	d.Impacts = []aiops.IncidentAffected{
		{EntityKey: "shop/service/gateway", Kind: "service", Via: "shop/service/checkout", Edge: "calls", Source: aiops.ImpactSourceCallerEdge, FirstSeen: t0.Add(time.Minute), FailedCalls: 27, PeakErrorPct: &pct},
		{EntityKey: "shop/ingress/gateway", Kind: "ingress", Via: "shop/service/gateway", Edge: "routes_to", Source: aiops.ImpactSourceIngressSLO, FirstSeen: t0.Add(time.Minute), FailedCalls: 29},
	}
	c := linkedChain(d)
	WithLinked(context.Background(), c, d, nil, nil, nil, t0.Add(time.Hour))
	got := roles(c)
	want := []string{"root:node-a"}
	for i := 9; i >= 2; i-- {
		want = append(want, fmt.Sprintf("impacted:web-%02d", i))
	}
	want = append(want, "impacted_more:", "affected:gateway", "affected:gateway")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("行 =\n%v\nwant\n%v", got, want)
	}
	if more := c.Lanes[9].Linked; more == nil || more.More != 2 || c.Lanes[9].Type != model.ChainLaneTypeMore {
		t.Errorf("合成一行「另有 2 起」：%+v", c.Lanes[9])
	}
	first := c.Lanes[1]
	if first.Linked == nil || first.Linked.IncidentID != "inc-09" || first.Type != "pod" || first.Entity.Key != "shop/pod/web-09" || first.OnsetIndex == nil || first.Note != model.ChainNoteLinked {
		t.Errorf("受影响一行带那一起的事件号、类型、起点：%+v", first)
	}
	gw := c.Lanes[10]
	if gw.Type != "service" || gw.Linked.Via != "shop/service/checkout" || *gw.Linked.FailedCalls != 27 || *gw.Linked.PeakErrorPct != 4.4 || gw.Metric != nil {
		t.Errorf("被连带的服务一行（不取曲线时没有曲线）：%+v %+v", gw, gw.Linked)
	}
}

// 被连带对象超过 8 个：其余合成「另有 N 个」
func TestWithLinked_AffectedFold(t *testing.T) {
	d := detailOf("shop/pod/checkout-1", member("shop", "pod", "checkout-1"))
	for i := 0; i < model.ChainLinkedMaxLanes+3; i++ {
		d.Impacts = append(d.Impacts, aiops.IncidentAffected{EntityKey: fmt.Sprintf("shop/service/caller-%02d", i), Kind: "service", Via: "shop/service/checkout", FirstSeen: t0})
	}
	c := linkedChain(d)
	WithLinked(context.Background(), c, d, nil, nil, nil, t0.Add(time.Hour))
	last := c.Lanes[len(c.Lanes)-1]
	if len(c.Lanes) != 1+model.ChainLinkedMaxLanes+1 || last.Role != model.ChainRoleAffectedMore || last.Linked.More != 3 {
		t.Errorf("被连带 8 行 + 「另有 3 个」：%v", roles(c))
	}
}

// 组员页：最上面一行是源头那一起的根因实体；本事件原本的「源头」一环改叫这一起的起点
func TestWithLinked_MemberShowsRootOnTop(t *testing.T) {
	d := detailOf("shop/pod/web-01", member("shop", "pod", "web-01"))
	d.Root = &aiops.IncidentLinkRef{IncidentID: "inc-root", State: aiops.StateIncident, Severity: "critical", StartedAt: t0.Add(-time.Minute), RootCause: "_cluster/node/node-a"}
	c := linkedChain(d)
	WithLinked(context.Background(), c, d, nil, nil, nil, t0.Add(time.Hour))
	if got := roles(c); !reflect.DeepEqual(got, []string{"linked_root:node-a", "local_root:web-01"}) {
		t.Fatalf("行 = %v", got)
	}
	if top := c.Lanes[0]; top.Linked.IncidentID != "inc-root" || top.Type != "node" || top.DelayFromRootSeconds != nil {
		t.Errorf("源头一行：%+v", top)
	}
}

// 没有关联、也没有被连带对象：链与原来一样
func TestWithLinked_NoLinksUnchanged(t *testing.T) {
	d := detailOf("shop/pod/checkout-1", member("shop", "pod", "checkout-1"), member("shop", "service", "checkout"))
	c := linkedChain(d)
	before := linkedChain(d)
	hist := &fakeHistory{}
	WithLinked(context.Background(), c, d, nil, hist, nil, t0.Add(time.Hour))
	if !reflect.DeepEqual(c, before) || len(hist.edgeNamespaces) != 0 || hist.ingress != 0 {
		t.Errorf("没有关联时链不变、不多查")
	}
	for _, l := range c.Lanes {
		if l.Linked != nil {
			t.Errorf("本事件的行 linked 为空：%+v", l)
		}
	}
}

// 被连带的服务行画它调那个对象失败的比例（调用一侧的按格统计，按命名空间问一次）、入口行画入口错误率；域名行不画
func TestWithLinked_AffectedSeries(t *testing.T) {
	d := detailOf("shop/pod/checkout-1", member("shop", "pod", "checkout-1"))
	d.Impacts = []aiops.IncidentAffected{
		{EntityKey: "shop/service/gateway", Kind: "service", Via: "shop/service/checkout", FirstSeen: t0},
		{EntityKey: "shop/ingress/gateway", Kind: "ingress", Via: "shop/service/gateway", FirstSeen: t0},
		{EntityKey: "_cluster/host/shop.example.com", Kind: "external", Via: "shop/ingress/gateway", FirstSeen: t0},
	}
	snap := &cluster.ClusterSnapshot{Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}}, {Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}}}}
	hist := &fakeHistory{
		callers: []apm.CallerEdgeSeries{{Namespace: "shop", Service: "gateway", PeerHost: "checkout.shop.svc.cluster.local", Calls: 200,
			Points: []apm.EdgePoint{{At: t0, Calls: 100, Errors: 5}, {At: t0.Add(time.Minute), Calls: 100, Errors: 0}}}},
		ingressPoints: []slo.SLOHistoryPoint{{Timestamp: t0, ServiceKey: "shop/gateway", ErrorRate: 1.7}},
	}
	c := Build(context.Background(), d, nil, snap, nil, t0.Add(time.Hour))
	WithLinked(context.Background(), c, d, nil, hist, snap, t0.Add(time.Hour))
	byName := map[string]model.ChainLane{}
	for _, l := range c.Lanes {
		byName[l.Type+"/"+l.Entity.Name] = l
	}
	at := func(l model.ChainLane) *float64 {
		if i := l.OnsetIndex; i != nil {
			return l.Values[*i]
		}
		return nil
	}
	if gw := byName["service/gateway"]; gw.Metric == nil || gw.Metric.Key != model.ChainMetricCallErrorRate || at(gw) == nil || *at(gw) != 5 {
		t.Errorf("服务行：调 checkout 失败 5%%：%+v", gw)
	}
	if ing := byName["ingress/gateway"]; ing.Metric == nil || ing.Metric.Key != model.ChainMetricIngressErrorRate || at(ing) == nil || *at(ing) != 1.7 || ing.Entity.Host != "" {
		t.Errorf("入口行：错误率 1.7%%：%+v", ing)
	}
	if host := byName["external/shop.example.com"]; host.Metric != nil || host.Entity.Host != "shop.example.com" {
		t.Errorf("域名行不画曲线：%+v", host)
	}
	if !reflect.DeepEqual(hist.edgeNamespaces, []string{"shop"}) || hist.ingress != 1 {
		t.Errorf("服务按命名空间问一次、入口问一次：%v %d", hist.edgeNamespaces, hist.ingress)
	}
}
