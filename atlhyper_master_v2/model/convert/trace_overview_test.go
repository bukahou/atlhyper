package convert

import (
	"testing"

	"AtlHyper/model_v3/apm"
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
	got := TraceOverview(services, topo, "checkout")
	if got.Requests != 412 || got.ErrorPct != 34 || got.P95Ms != 1820 {
		t.Errorf("四个数：%+v", got)
	}
	if got.Slowest == nil || got.Slowest.Name != "postgresql:inv" || got.Slowest.Type != "database" || got.Slowest.SharePct != 92 {
		t.Errorf("最慢的一段是这个服务时间占比最大的下游：%+v", got.Slowest)
	}
	if len(got.Services) != 2 || got.Services[0] != "gateway" {
		t.Errorf("服务按请求数从多到少：%v", got.Services)
	}
	if def := TraceOverview(services, topo, ""); def.Service != "gateway" {
		t.Errorf("没指定服务时取请求最多的：%s", def.Service)
	}
	if TraceOverview(services, topo, "nope") != nil || TraceOverview(nil, nil, "nope") != nil {
		t.Error("指定的服务不在这个时间窗里时返回 nil")
	}
	if empty := TraceOverview(nil, nil, ""); empty == nil || empty.Service != "" || empty.Services == nil || len(empty.Services) != 0 {
		t.Errorf("一个服务都没有、也没指定时：空的汇总（不是取不到）：%+v", empty)
	}
	if noTopo := TraceOverview(services, nil, "checkout"); noTopo.Slowest != nil {
		t.Error("没有拓扑时最慢的一段为 null")
	}
}
