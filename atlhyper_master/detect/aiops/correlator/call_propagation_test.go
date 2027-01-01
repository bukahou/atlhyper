// atlhyper_master_v2/aiops/correlator/call_propagation_test.go
package correlator

import (
	"testing"

	"AtlHyper/atlhyper_master/detect/aiops/risk"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 按 Agent 上报的拓扑建图后传播：调用方每次都读到被调方算完的分，单向与互相调用都一样
func TestBuildFromSnapshot_CallerRiskSameEveryRun(t *testing.T) {
	gateway := aiops.EntityKey("shop", "service", "gateway")
	checkout := aiops.EntityKey("shop", "service", "checkout")
	for _, mutual := range []bool{false, true} {
		topo := &apm.Topology{
			Nodes: []apm.TopologyNode{
				{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service"},
				{Id: "shop/checkout", Name: "checkout", Namespace: "shop", Type: "service"},
			},
			Edges: []apm.TopologyEdge{{Source: "shop/gateway", Target: "shop/checkout", CallCount: 500}},
		}
		if mutual {
			topo.Edges = append(topo.Edges, apm.TopologyEdge{Source: "shop/checkout", Target: "shop/gateway", CallCount: 5})
		}
		g := BuildFromSnapshot("cluster-a", &cluster.ClusterSnapshot{}, &cluster.OTelSnapshot{APMTopology: topo}, nil)
		if len(g.Nodes) != 2 || len(g.Edges) == 0 {
			t.Fatalf("mutual=%v: unexpected graph %d nodes %d edges", mutual, len(g.Nodes), len(g.Edges))
		}
		for i := 0; i < 200; i++ {
			r, paths := risk.Propagate(g, map[string]float64{checkout: 1}, 0.6)
			if r[gateway] < 0.4-1e-9 || r[gateway] > 0.4+1e-9 || len(paths) != 1 {
				t.Fatalf("mutual=%v run %d: gateway = %v, paths = %d; want 0.4 and 1 path", mutual, i, r[gateway], len(paths))
			}
		}
	}
}
