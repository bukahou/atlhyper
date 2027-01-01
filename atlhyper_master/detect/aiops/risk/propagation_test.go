// atlhyper_master_v2/aiops/risk/propagation_test.go
// 图传播：服务调服务时结果与遍历顺序无关
package risk

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

const propagationRuns = 200

// svcKey 测试用的服务实体键
func svcKey(name string) string { return aiops.EntityKey("shop", "service", name) }

// callGraph 只有服务与 calls 边的图；edges 为 [调用方, 被调方]
func callGraph(names []string, edges [][2]string) *aiops.DependencyGraph {
	g := aiops.NewDependencyGraph("cluster-a")
	for _, n := range names {
		g.AddNode(svcKey(n), "service", "shop", n, nil)
	}
	for _, e := range edges {
		g.AddEdge(svcKey(e[0]), svcKey(e[1]), "calls", 1.0)
	}
	g.RebuildIndex()
	return g
}

// propagateRepeatedly 同一张图同一组输入算 propagationRuns 次，每次结果都要与第一次逐项相同
func propagateRepeatedly(t *testing.T, g *aiops.DependencyGraph, weighted map[string]float64) map[string]float64 {
	t.Helper()
	first, _ := Propagate(g, weighted, 0.6)
	for i := 1; i < propagationRuns; i++ {
		got, _ := Propagate(g, weighted, 0.6)
		for k, v := range first {
			if got[k] != v {
				t.Fatalf("run %d: %s = %v, first run = %v", i, k, got[k], v)
			}
		}
	}
	return first
}

func assertRisk(t *testing.T, risks map[string]float64, key string, want float64) {
	t.Helper()
	if math.Abs(risks[key]-want) > 1e-9 {
		t.Errorf("%s = %.6f, want %.6f", key, risks[key], want)
	}
}

// 调用方读到的是被调方算完的分：0.6×0 + 0.4×1 = 0.4，每次都一样
func TestPropagate_CallerReadsFinishedCallee(t *testing.T) {
	g := callGraph([]string{"gateway", "checkout"}, [][2]string{{"gateway", "checkout"}})
	risks := propagateRepeatedly(t, g, map[string]float64{svcKey("checkout"): 1})
	assertRisk(t, risks, svcKey("gateway"), 0.4)
	assertRisk(t, risks, svcKey("checkout"), 1)
}

// 链式 gateway → checkout → payment：payment 的分一跳一跳传上来
func TestPropagate_CallChain(t *testing.T) {
	g := callGraph([]string{"gateway", "checkout", "payment"}, [][2]string{{"gateway", "checkout"}, {"checkout", "payment"}})
	risks := propagateRepeatedly(t, g, map[string]float64{svcKey("payment"): 1})
	assertRisk(t, risks, svcKey("payment"), 1)
	assertRisk(t, risks, svcKey("checkout"), 0.4)
	assertRisk(t, risks, svcKey("gateway"), 0.16)
}

// 服务名的字母顺序、节点与边的加入顺序都不影响结果
func TestPropagate_IndependentOfNamesAndInsertionOrder(t *testing.T) {
	forward := callGraph([]string{"a", "b", "c"}, [][2]string{{"a", "b"}, {"b", "c"}})
	backward := callGraph([]string{"c", "b", "a"}, [][2]string{{"c", "b"}, {"b", "a"}})
	rf := propagateRepeatedly(t, forward, map[string]float64{svcKey("c"): 1})
	rb := propagateRepeatedly(t, backward, map[string]float64{svcKey("a"): 1})
	assertRisk(t, rf, svcKey("a"), 0.16)
	assertRisk(t, rb, svcKey("c"), 0.16)
	assertRisk(t, rf, svcKey("b"), rb[svcKey("b")])
}

// 互相调用：每条环内的边读的是对方「不算环内传播」时的分，分不会绕回来放大
func TestPropagate_MutualCallsDeterministic(t *testing.T) {
	g := callGraph([]string{"gateway", "checkout"}, [][2]string{{"gateway", "checkout"}, {"checkout", "gateway"}})
	risks := propagateRepeatedly(t, g, map[string]float64{svcKey("checkout"): 1})
	assertRisk(t, risks, svcKey("gateway"), 0.4)
	// checkout 读 gateway 不算环内传播时的分 0，不是 gateway 从自己这里拿走的 0.4
	assertRisk(t, risks, svcKey("checkout"), 1)
}

// 环外的依赖照常带进环里：gateway ↔ checkout，checkout → payment
func TestPropagate_CycleWithOutsideDependency(t *testing.T) {
	g := callGraph([]string{"gateway", "checkout", "payment"},
		[][2]string{{"gateway", "checkout"}, {"checkout", "gateway"}, {"checkout", "payment"}})
	risks := propagateRepeatedly(t, g, map[string]float64{svcKey("payment"): 1})
	// checkout 不算环内传播：0.4 × (0 + 1) / 2 = 0.2；gateway 读它：0.4 × 0.2 = 0.08
	assertRisk(t, risks, svcKey("checkout"), 0.2)
	assertRisk(t, risks, svcKey("gateway"), 0.08)
	assertRisk(t, risks, svcKey("payment"), 1)
}

// 三个服务成环：分只沿环走一跳，不绕回起点
func TestPropagate_ThreeServiceCycle(t *testing.T) {
	g := callGraph([]string{"a", "b", "c"}, [][2]string{{"a", "b"}, {"b", "c"}, {"c", "a"}})
	risks := propagateRepeatedly(t, g, map[string]float64{svcKey("a"): 1})
	assertRisk(t, risks, svcKey("a"), 1)
	assertRisk(t, risks, svcKey("c"), 0.4) // c 调 a
	assertRisk(t, risks, svcKey("b"), 0)   // b 调 c，读 c 不算环内传播时的分 0
}

// 传播路径也每次相同
func TestPropagate_PathsDeterministic(t *testing.T) {
	g := callGraph([]string{"gateway", "checkout", "payment"},
		[][2]string{{"gateway", "checkout"}, {"checkout", "gateway"}, {"checkout", "payment"}})
	weighted := map[string]float64{svcKey("payment"): 1, svcKey("gateway"): 0.5}
	_, first := Propagate(g, weighted, 0.6)
	if len(first) == 0 {
		t.Fatal("expected propagation paths")
	}
	for i := 1; i < propagationRuns; i++ {
		_, got := Propagate(g, weighted, 0.6)
		if len(got) != len(first) {
			t.Fatalf("run %d: %d paths, first run %d", i, len(got), len(first))
		}
		for j := range got {
			if *got[j] != *first[j] {
				t.Fatalf("run %d path %d: %+v, first run %+v", i, j, *got[j], *first[j])
			}
		}
	}
}

// 对照：没有服务间调用边的图（Node / Pod / Service / Ingress），结果与按层次计算逐项相同
func TestPropagate_NoCallEdgesMatchesLayeredOrder(t *testing.T) {
	g := aiops.NewDependencyGraph("cluster-a")
	g.AddNode("_cluster/node/node-a", "node", "_cluster", "node-a", nil)
	g.AddNode("_cluster/node/node-b", "node", "_cluster", "node-b", nil)
	pods := []string{"gateway-1", "gateway-2", "checkout-1"}
	for _, p := range pods {
		g.AddNode(aiops.EntityKey("shop", "pod", p), "pod", "shop", p, nil)
	}
	g.AddNode(svcKey("gateway"), "service", "shop", "gateway", nil)
	g.AddNode(svcKey("checkout"), "service", "shop", "checkout", nil)
	g.AddNode(aiops.EntityKey("shop", "ingress", "web"), "ingress", "shop", "web", nil)
	g.AddNode(aiops.EntityKey("_cluster", "logs", "global"), "logs", "_cluster", "Log Summary", nil)
	g.AddEdge(aiops.EntityKey("shop", "pod", "gateway-1"), "_cluster/node/node-a", "runs_on", 1)
	g.AddEdge(aiops.EntityKey("shop", "pod", "gateway-2"), "_cluster/node/node-b", "runs_on", 1)
	g.AddEdge(aiops.EntityKey("shop", "pod", "checkout-1"), "_cluster/node/node-b", "runs_on", 1)
	g.AddEdge(svcKey("gateway"), aiops.EntityKey("shop", "pod", "gateway-1"), "selects", 1)
	g.AddEdge(svcKey("gateway"), aiops.EntityKey("shop", "pod", "gateway-2"), "selects", 1)
	g.AddEdge(svcKey("checkout"), aiops.EntityKey("shop", "pod", "checkout-1"), "selects", 1)
	g.AddEdge(aiops.EntityKey("shop", "ingress", "web"), svcKey("gateway"), "routes_to", 1)
	g.AddEdge(aiops.EntityKey("shop", "ingress", "web"), svcKey("gateway"), "routes_to", 1)
	g.AddEdge(aiops.EntityKey("shop", "ingress", "web"), svcKey("checkout"), "routes_to", 1)
	g.AddEdge(aiops.EntityKey("shop", "ingress", "web"), svcKey("missing"), "routes_to", 1) // 指向图外的键
	g.RebuildIndex()
	weighted := map[string]float64{
		"_cluster/node/node-b":                        0.7,
		aiops.EntityKey("shop", "pod", "gateway-1"):   0.3,
		svcKey("checkout"):                            0.5,
		aiops.EntityKey("_cluster", "logs", "global"): 0.2,
	}
	got, gotPaths := Propagate(g, weighted, 0.6)
	want, wantPaths := layeredPropagate(g, weighted, 0.6)
	if len(got) != len(want) {
		t.Fatalf("got %d entities, want %d", len(got), len(want))
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, layered order = %v", k, got[k], v)
		}
	}
	if pathSet(gotPaths) != pathSet(wantPaths) {
		t.Errorf("paths differ:\n got  %s\n want %s", pathSet(gotPaths), pathSet(wantPaths))
	}
}

// layeredPropagate 按层次（node → pod → service → ingress）逐个计算；没有同层依赖时它的结果与顺序无关，作对照
func layeredPropagate(g *aiops.DependencyGraph, weighted map[string]float64, selfWeight float64) (map[string]float64, []*aiops.PropagationPath) {
	layer := map[string]int{"node": 0, "pod": 1, "service": 2, "ingress": 3}
	keys := make([]string, 0, len(g.Nodes))
	for k := range g.Nodes {
		keys = append(keys, k)
	}
	sort.SliceStable(keys, func(i, j int) bool { return layer[g.Nodes[keys[i]].Type] < layer[g.Nodes[keys[j]].Type] })
	final := map[string]float64{}
	var paths []*aiops.PropagationPath
	for _, k := range keys {
		deps := g.Adjacency()[k]
		var propagated, total float64
		var mine []*aiops.PropagationPath
		var terms []float64
		for _, d := range deps {
			w := 1.0 / float64(len(deps))
			for _, e := range g.Edges {
				if e.From == k && e.To == d && e.Weight > 0 {
					w = e.Weight
					break
				}
			}
			propagated += w * final[d]
			total += w
			if final[d] > 0 {
				typ := ""
				for _, e := range g.Edges {
					if e.From == k && e.To == d {
						typ = e.Type
						break
					}
				}
				mine = append(mine, &aiops.PropagationPath{From: d, To: k, EdgeType: typ, DependencyRisk: final[d]})
				terms = append(terms, w*final[d])
			}
		}
		if total > 0 {
			propagated /= total
		}
		final[k] = math.Min(1, math.Max(weighted[k], selfWeight*weighted[k]+(1-selfWeight)*propagated))
		// 贡献：最终分比自身分多出的部分，按加权项占比分到各条
		var termSum float64
		for _, t := range terms {
			termSum += t
		}
		for i, p := range mine {
			if increase := final[k] - weighted[k]; increase > 0 && termSum > 0 {
				p.Contribution = increase * terms[i] / termSum
			}
		}
		paths = append(paths, mine...)
	}
	return final, paths
}

// pathSet 路径按内容排序后拼成一个串，便于比较（不比顺序）
func pathSet(paths []*aiops.PropagationPath) string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, p.From+">"+p.To+":"+p.EdgeType+":"+strconv.FormatFloat(p.Contribution, 'g', -1, 64)+":"+strconv.FormatFloat(p.DependencyRisk, 'g', -1, 64))
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}
