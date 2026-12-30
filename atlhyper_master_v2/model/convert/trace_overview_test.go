package convert

import (
	"testing"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

func TestTraceOverview(t *testing.T) {
	services := []apm.APMService{
		{Name: "checkout", Namespace: "shop", SpanCount: 412, SuccessRate: 0.66, P95Ms: 1820},
		{Name: "gateway", Namespace: "shop", SpanCount: 900, SuccessRate: 1, P95Ms: 210},
	}
	topo := &apm.Topology{
		Nodes: []apm.TopologyNode{{Id: "postgresql:inv", Name: "postgresql:inv", Type: "database"}, {Id: "shop/auth", Name: "auth", Type: "service"}},
		Edges: []apm.TopologyEdge{
			{Source: "shop/checkout", Target: "shop/auth", TimeSharePct: 2},
			{Source: "shop/checkout", Target: "postgresql:inv", TimeSharePct: 92},
			{Source: "shop/gateway", Target: "shop/checkout", TimeSharePct: 99},
		},
	}
	got := TraceOverview(nil, services, topo, "checkout", apm.ServiceScope{})
	if got.Requests != 412 || got.ErrorPct != 34 || got.P95Ms != 1820 {
		t.Errorf("四个数：%+v", got)
	}
	if got.Slowest == nil || got.Slowest.Name != "postgresql:inv" || got.Slowest.Type != "database" || got.Slowest.SharePct != 92 {
		t.Errorf("最慢的一段是这个服务时间占比最大的下游：%+v", got.Slowest)
	}
	if len(got.Services) != 2 || got.Services[0] != "gateway" {
		t.Errorf("服务按请求数从多到少：%v", got.Services)
	}
	if def := TraceOverview(nil, services, topo, "", apm.ServiceScope{}); def.Service != "gateway" {
		t.Errorf("没指定服务时取请求最多的：%s", def.Service)
	}
	if TraceOverview(nil, services, topo, "nope", apm.ServiceScope{}) != nil || TraceOverview(nil, nil, nil, "nope", apm.ServiceScope{}) != nil {
		t.Error("指定的服务不在这个时间窗里时返回 nil")
	}
	if empty := TraceOverview(nil, nil, nil, "", apm.ServiceScope{}); empty == nil || empty.Service != "" || empty.Services == nil || len(empty.Services) != 0 {
		t.Errorf("一个服务都没有、也没指定时：空的汇总（不是取不到）：%+v", empty)
	}
	if noTopo := TraceOverview(nil, services, nil, "checkout", apm.ServiceScope{}); noTopo.Slowest != nil {
		t.Error("没有拓扑时最慢的一段为 null")
	}
}

// 最花时间的下游读合成的调用边（与服务详情同一处 callgraph）：被调方没有自己的段时，调用方记的那一条照样算进来
func TestTraceOverview_SlowestFromCallerSide(t *testing.T) {
	services := []apm.APMService{{Name: "checkout", Namespace: "shop", SpanCount: 50, SuccessRate: 0.5, P95Ms: 10000}}
	topo := &apm.Topology{
		Nodes:      []apm.TopologyNode{{Id: "shop/checkout", Name: "checkout", Namespace: "shop", Type: "service"}, {Id: "postgresql:inv", Name: "postgresql:inv", Type: "database"}},
		Edges:      []apm.TopologyEdge{{Source: "shop/checkout", Target: "postgresql:inv", TimeSharePct: 20}},
		CallerSide: true,
		CallerEdges: []apm.CallerEdge{
			{Namespace: "shop", Service: "checkout", PeerHost: "payment.shop.svc.cluster.local", Calls: 50, Errors: 50, TimeSharePct: 70},
		},
	}
	snap := &cluster.ClusterSnapshot{Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "payment"}}}}
	got := TraceOverview(snap, services, topo, "checkout", apm.ServiceScope{})
	if got.Slowest == nil || got.Slowest.Name != "payment" || got.Slowest.Type != "service" || got.Slowest.SharePct != 70 {
		t.Errorf("最花时间的下游应是调用方记的 payment（70%%）：%+v", got.Slowest)
	}
	// 快照拿不到时认不出对端：只剩数据库那一条
	if got := TraceOverview(nil, services, topo, "checkout", apm.ServiceScope{}); got.Slowest == nil || got.Slowest.Name != "postgresql:inv" {
		t.Errorf("没有快照：%+v", got.Slowest)
	}
}
