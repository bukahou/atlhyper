package risk

import (
	"math"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 三条等权依赖、自身为 0：边的六种先后算出的分逐位相同，等级相同（0.15、0.41、0.94 的平均 × 0.4 正好在「低」的门槛上）
func TestPropagate_SumIndependentOfEdgeOrder(t *testing.T) {
	deps := []string{"b", "c", "d"}
	for _, risks := range [][]float64{{0.15, 0.41, 0.94}, {0.94, 0.41, 0.15}} {
		weighted := map[string]float64{}
		for i, d := range deps {
			weighted[svcKey(d)] = risks[i]
		}
		var got []float64
		for _, order := range [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
			var edges [][2]string
			for _, i := range order {
				edges = append(edges, [2]string{"a", deps[i]})
			}
			final, _ := Propagate(callGraph([]string{"a", "b", "c", "d"}, edges), weighted, 0.6)
			got = append(got, final[svcKey("a")])
		}
		for i, v := range got {
			if v != got[0] {
				t.Errorf("%v：第 %d 种先后 %v，第一种 %v", risks, i, v, got[0])
			}
		}
		if aiops.RiskLevel(got[0]) != "low" {
			t.Errorf("%v：%v 判成 %s，want low", risks, got[0], aiops.RiskLevel(got[0]))
		}
	}
}

// 同一对端点的几条边各按自己的权重与类型计入（不是都用先到的那条）；贡献按各条的加权项分净增，与边的先后无关
func TestPropagate_ParallelEdgesEachCount(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		g := aiops.NewDependencyGraph("cluster-a")
		for _, k := range []string{"a", "b", "c"} {
			g.AddNode(svcKey(k), "service", "shop", k, nil)
		}
		g.AddEdge(svcKey("a"), svcKey("b"), "calls", 1)
		g.AddEdge(svcKey("a"), svcKey("b"), "selects", 3)
		g.AddEdge(svcKey("a"), svcKey("c"), "calls", 1)
		if reverse {
			slices.Reverse(g.Edges)
		}
		g.RebuildIndex()
		final, paths := Propagate(g, map[string]float64{svcKey("b"): 1}, 0.6)
		byType := map[string]float64{}
		for _, p := range paths {
			if p.To == svcKey("a") {
				byType[p.EdgeType] += p.Contribution
			}
		}
		// (1×1 + 3×1 + 1×0) / 5 × 0.4 = 0.32；净增 0.32 按加权项 1 : 3 分
		if math.Abs(final[svcKey("a")]-0.32) > 1e-12 || math.Abs(byType["calls"]-0.08) > 1e-12 || math.Abs(byType["selects"]-0.24) > 1e-12 {
			t.Errorf("reverse=%v：a = %v，贡献 %v；want 0.32、calls 0.08、selects 0.24", reverse, final[svcKey("a")], byType)
		}
	}
}
