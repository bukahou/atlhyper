package core

import (
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/baseline"
	"AtlHyper/atlhyper_master_v2/aiops/correlator"
	"AtlHyper/atlhyper_master_v2/aiops/risk"
)

// causalTreeOf 按给定先后加边建图，查 a 的上下游树，写成「方向 层 键」的有序列表
func causalTreeOf(t *testing.T, edges [][2]string) []string {
	t.Helper()
	g := aiops.NewDependencyGraph("c1")
	for _, k := range []string{"a", "b", "c"} {
		g.AddNode("shop/service/"+k, "service", "shop", k, nil)
	}
	for _, e := range edges {
		g.AddEdge("shop/service/"+e[0], "shop/service/"+e[1], "calls", 1)
	}
	g.RebuildIndex()
	e := &engine{corr: correlator.NewCorrelator(), stateManager: baseline.NewStateManager(nil), scorer: risk.NewScorer(nil),
		anomalyCache: map[string][]*aiops.AnomalyResult{"c1": {
			{EntityKey: "shop/service/b", MetricName: aiops.MetricAPMHighErrorRate, IsAnomaly: true},
			{EntityKey: "shop/service/c", MetricName: aiops.MetricAPMHighErrorRate, IsAnomaly: true},
		}}}
	e.corr.Update("c1", g)
	var out []string
	var walk func(nodes []*aiops.CausalTreeNode, depth string)
	walk = func(nodes []*aiops.CausalTreeNode, depth string) {
		for _, n := range nodes {
			out = append(out, n.Direction+" "+depth+" "+strings.TrimPrefix(n.EntityKey, "shop/service/"))
			walk(n.Children, depth+"+")
		}
	}
	walk(e.buildCausalTree("c1", "shop/service/a"), "")
	return out
}

// 直接依赖都在第一层：先登记两个方向的全部直连再扩第二层，结果与边的先后无关；互相调用的对方上下游都列
func TestBuildCausalTree_DirectNeighborsFirst(t *testing.T) {
	ab, bc, ac, ba := [2]string{"a", "b"}, [2]string{"b", "c"}, [2]string{"a", "c"}, [2]string{"b", "a"}
	want := []string{"downstream  b", "downstream  c"}
	for _, edges := range [][][2]string{{ab, bc, ac}, {ac, bc, ab}, {bc, ab, ac}} {
		if got := causalTreeOf(t, edges); !slices.Equal(got, want) {
			t.Errorf("边 %v：%v，want %v", edges, got, want)
		}
	}
	want = []string{"upstream  b", "downstream  b", "downstream + c"}
	for _, edges := range [][][2]string{{ab, ba, bc}, {ba, bc, ab}, {bc, ab, ba}} {
		if got := causalTreeOf(t, edges); !slices.Equal(got, want) {
			t.Errorf("互相调用 %v：%v，want %v", edges, got, want)
		}
	}
}
