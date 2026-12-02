package chain

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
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
	db := cluster.APMEdgeTimeSeries{Source: "shop/checkout", Target: "postgresql:orders"}
	for i := -30; i <= 30; i++ {
		db.Points = append(db.Points, cluster.APMEdgePoint{Timestamp: t0.Add(time.Duration(i) * time.Minute), P95Ms: 10 + float64(i)})
	}
	snap.OTel.APMEdgeSeries = []cluster.APMEdgeTimeSeries{db}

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
	if orders.Metric == nil || orders.Metric.Key != model.ChainMetricDependencyP95 || orders.Values[8] == nil || *orders.Values[8] != 10 || orders.OnsetIndex != nil {
		t.Errorf("数据库那行的曲线：%+v", orders)
	}
	if pay == nil || pay.Status != "unavailable" || pay.Reason != model.ChainReasonNoSeries || pay.Entity.Key != "shop/service/payment" {
		t.Errorf("没有序列的下游：%+v", pay)
	}

	ev := Evidence(orders, snap)
	if ev.Why == nil || ev.Why.Phrase.Code != insight.CodeWhyDependency || len(ev.Sections) != 1 || ev.Sections[0].Title.Params["via"] != "shop/checkout" {
		t.Errorf("依赖行的证据：%+v", ev)
	}
}
