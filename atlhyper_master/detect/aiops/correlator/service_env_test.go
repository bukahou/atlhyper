package correlator

import (
	"slices"
	"sort"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/log"
	"AtlHyper/model_v3/slo"
)

// 一个（命名空间，服务名）有两个环境（K8s 落点不同）、一个只有一个环境、一个没报环境
func twoEnvSnapshot() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}},
			{Summary: cluster.ServiceSummary{Namespace: "ops", Name: "legacy"}},
		},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{
				{Namespace: "shop", Name: "gateway", Environment: "dev", K8sNamespace: "shop"},
				{Namespace: "shop", Name: "gateway", Environment: "prod", K8sNamespace: "shop-prod"},
				{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop"},
				{Namespace: "ops", Name: "legacy"},
			},
			APMTopology: &apm.Topology{
				Nodes: []apm.TopologyNode{
					{Id: "shop/gateway@dev", Name: "gateway", Namespace: "shop", Environment: "dev", Type: "service"},
					{Id: "shop/gateway@prod", Name: "gateway", Namespace: "shop", Environment: "prod", Type: "service"},
					{Id: "shop/checkout@dev", Name: "checkout", Namespace: "shop", Environment: "dev", Type: "service"},
				},
				Edges: []apm.TopologyEdge{{Source: "shop/gateway@dev", Target: "shop/checkout@dev", CallCount: 5}},
			},
			LogsSummary: &log.Summary{ServiceErrors: []log.ServiceErrorCount{
				{Namespace: "shop", Service: "checkout", Count: 3},
				{Namespace: "ops", Service: "legacy", Count: 1},
			}},
			SLOIngress: []slo.IngressSLO{{ServiceKey: "shop/checkout"}},
		},
	}
}

func serviceKeysOf(g *aiops.DependencyGraph) []string {
	var out []string
	for k, n := range g.Nodes {
		if n.Type == "service" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// 同一个（命名空间，服务名）的两个环境是两个实体；只有一个环境的服务，K8s Service、入口、日志都并到带环境的那一个；
// 没报环境的服务键与以前一样
func TestBuildFromSnapshot_ServiceEnvironments(t *testing.T) {
	snap := twoEnvSnapshot()
	g := BuildFromSnapshot("c1", snap, snap.OTel, nil)
	want := []string{"ops/service/legacy", "shop/service/checkout@dev", "shop/service/gateway@dev", "shop/service/gateway@prod"}
	if got := serviceKeysOf(g); !slices.Equal(got, want) {
		t.Fatalf("服务实体：%v\nwant %v", got, want)
	}
	hasEdge := func(from, to, typ string) bool {
		for _, e := range g.Edges {
			if e.From == from && e.To == to && e.Type == typ {
				return true
			}
		}
		return false
	}
	if !hasEdge("shop/service/gateway@dev", "shop/service/checkout@dev", "calls") {
		t.Error("调用边两端带各自的环境")
	}
	if hasEdge("shop/service/gateway@prod", "shop/service/checkout@dev", "calls") {
		t.Error("另一个环境没有这条调用")
	}
	if !hasEdge(aiops.IngressEntityKey("shop/checkout"), "shop/service/checkout@dev", "routes_to") {
		t.Error("入口连到只有一个环境的服务实体上")
	}
}

// 旧版 Agent（都不带环境）：键、边与以前逐项相同
func TestBuildFromSnapshot_LegacyAgentKeysUnchanged(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}}},
		Pods:     []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-1"}, Labels: map[string]string{"app": "checkout"}}},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{{Namespace: "shop", Name: "gateway"}, {Namespace: "shop", Name: "checkout"}},
			APMTopology: &apm.Topology{
				Nodes: []apm.TopologyNode{{Id: "shop/gateway", Name: "gateway", Namespace: "shop"}, {Id: "shop/checkout", Name: "checkout", Namespace: "shop"}},
				Edges: []apm.TopologyEdge{{Source: "shop/gateway", Target: "shop/checkout", CallCount: 5}},
			},
		},
	}
	g := BuildFromSnapshot("c1", snap, snap.OTel, nil)
	if got := serviceKeysOf(g); !slices.Equal(got, []string{"shop/service/checkout", "shop/service/gateway"}) {
		t.Fatalf("服务实体：%v", got)
	}
	var calls, selects int
	for _, e := range g.Edges {
		switch {
		case e.Type == "calls" && e.From == "shop/service/gateway" && e.To == "shop/service/checkout":
			calls++
		case e.Type == "selects" && e.From == "shop/service/checkout" && e.To == aiops.EntityKey("shop", "pod", "checkout-1"):
			selects++
		}
	}
	if calls != 1 || selects != 1 {
		t.Errorf("calls=%d selects=%d", calls, selects)
	}
}

// 换键之前缓存的调用边（端点是不带环境的旧键）：新图里同一个（命名空间，服务名）只有一个带环境的实体时换到它上面补，
// 旧键不作为没有数据的实体留在图里
func TestCorrelatorCache_RekeysLegacyServiceEdges(t *testing.T) {
	c := NewCorrelator()
	old := aiops.NewDependencyGraph("c1")
	old.AddNode("shop/service/gateway", "service", "shop", "gateway", nil)
	old.AddNode("shop/service/checkout", "service", "shop", "checkout", nil)
	old.AddEdge("shop/service/gateway", "shop/service/checkout", "calls", 1)
	old.RebuildIndex()
	c.Update("c1", old)

	next := aiops.NewDependencyGraph("c1") // 这一轮没流量、没有调用边，两端换成了带环境的键
	next.AddNode("shop/service/gateway@dev", "service", "shop", "gateway", nil)
	next.AddNode("shop/service/checkout@dev", "service", "shop", "checkout", nil)
	next.RebuildIndex()
	c.Update("c1", next)
	g := c.GetGraph("c1")
	if g.Nodes["shop/service/gateway"] != nil || g.Nodes["shop/service/checkout"] != nil {
		t.Errorf("旧键不应留在图里：%v", serviceKeysOf(g))
	}
	found := false
	for _, e := range g.Edges {
		if e.Type == "calls" && e.From == "shop/service/gateway@dev" && e.To == "shop/service/checkout@dev" {
			found = true
		}
	}
	if !found {
		t.Errorf("缓存的调用边换到新键上：%+v", g.Edges)
	}
}
