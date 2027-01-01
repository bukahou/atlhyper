// atlhyper_master_v2/aiops/risk/propagation.go
// Stage 3: 沿依赖图传播风险
// 按依赖先后计算: 依赖先算（Node → Pod → Service → Ingress，服务调服务时被调方先算）
// R_final(v) = α × R_weighted(v) + (1-α) × avg(R_final of dependencies)
package risk

import (
	"cmp"
	"slices"
	"sort"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// Propagate 沿依赖图传播风险
// 计算顺序按依赖：一个实体的全部依赖算完了才算它（Node → Pod → Service → Ingress，服务调服务时被调方先算），
// 结果与 map 遍历顺序、名字、加入顺序都无关。
// 依赖成环（服务互相调用）时，环内的依赖读它「不算环内传播」的分（环内依赖按 0 计，环外依赖照常），
// 分沿环只走一跳、不会绕回起点放大。
// 最近没调用的 calls 边（GraphEdge.Idle）不参与：既不传分，也不算进成环与先后（与图上没有这条边时结果相同）
func Propagate(
	graph *aiops.DependencyGraph,
	weightedRisks map[string]float64,
	selfWeight float64,
) (map[string]float64, []*aiops.PropagationPath) {
	finalRisks := make(map[string]float64, len(graph.Nodes))
	var paths []*aiops.PropagationPath

	// 预建边索引: from -> edges（同一对端点的几条边各算一条，各按自己的权重与类型）；最近没调用的边不算
	edgeByFrom := make(map[string][]*aiops.GraphEdge)
	adjacency := make(map[string][]string)
	for _, edge := range graph.Edges {
		if !edge.InUse() {
			continue
		}
		edgeByFrom[edge.From] = append(edgeByFrom[edge.From], edge)
		adjacency[edge.From] = append(adjacency[edge.From], edge.To)
	}

	// mix 按依赖当前可读的分算一个实体；record 为 true 时记下传播路径
	mix := func(entityKey string, depRisk func(string) float64, record bool) float64 {
		rWeighted := weightedRisks[entityKey]

		// 该实体的下游依赖：从它出发的每一条边（边权 ≤ 0 的按 1/边数）
		edges := edgeByFrom[entityKey]
		var propagatedRisk float64
		var mine []*aiops.PropagationPath // 这个实体的传播路径，贡献等最终分算出来再分
		var terms []float64               // 各条路径的加权项（边权 × 依赖的分）
		if len(edges) > 0 {
			weighted := make([]float64, 0, len(edges)) // 全部边的加权项（含依赖为 0 的）
			weights := make([]float64, 0, len(edges))
			for _, edge := range edges {
				edgeWeight := 1.0 / float64(len(edges))
				if edge.Weight > 0 {
					edgeWeight = edge.Weight
				}
				r := depRisk(edge.To)
				weighted = append(weighted, edgeWeight*r)
				weights = append(weights, edgeWeight)
				if record && r > 0 {
					mine = append(mine, &aiops.PropagationPath{From: edge.To, To: entityKey, EdgeType: edge.Type, DependencyRisk: r})
					terms = append(terms, edgeWeight*r)
				}
			}
			if totalWeight := sortedSum(weights); totalWeight > 0 {
				propagatedRisk = sortedSum(weighted) / totalWeight
			}
		}

		// R_final = max(R_weighted, α × R_weighted + (1-α) × propagated)
		// max 确保传播不会稀释实体自身风险（健康依赖不应压低本体异常）
		final := selfWeight*rWeighted + (1-selfWeight)*propagatedRisk
		if rWeighted > final {
			final = rWeighted
		}
		if final > 1.0 {
			final = 1.0
		}
		// 贡献 = 传播让最终分多出的部分（最终分 − 自身分），按各条的加权项占比分；传播没生效（自身分更高）时都是 0
		termSum := sortedSum(terms)
		for i, p := range mine {
			if increase := final - rWeighted; increase > 0 && termSum > 0 {
				p.Contribution = increase * terms[i] / termSum
			}
		}
		// 路径按依赖、关系排好（与边的先后无关）
		slices.SortStableFunc(mine, func(a, b *aiops.PropagationPath) int {
			return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.EdgeType, b.EdgeType))
		})
		paths = append(paths, mine...)
		return final
	}
	readFinal := func(key string) float64 { return finalRisks[key] }

	for _, comp := range dependencyOrder(graph, adjacency) {
		if !comp.cyclic {
			key := comp.keys[0]
			finalRisks[key] = mix(key, readFinal, true)
			continue
		}
		inComp := make(map[string]bool, len(comp.keys))
		for _, key := range comp.keys {
			inComp[key] = true
		}
		// 先算每个成员不算环内传播的分（环内依赖按 0 计），再让环内依赖读这个分
		base := make(map[string]float64, len(comp.keys))
		for _, key := range comp.keys {
			base[key] = mix(key, func(dep string) float64 {
				if inComp[dep] {
					return 0
				}
				return finalRisks[dep]
			}, false)
		}
		for _, key := range comp.keys {
			finalRisks[key] = mix(key, func(dep string) float64 {
				if inComp[dep] {
					return base[dep]
				}
				return finalRisks[dep]
			}, true)
		}
	}

	return finalRisks, paths
}

// sortedSum 从小到大加：浮点加法不满足结合律，按边的先后加会差最后一位（0.2 与 0.19999999999999998 落在等级门槛两边），
// 排好再加结果与边的先后无关
func sortedSum(values []float64) float64 {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	var sum float64
	for _, v := range sorted {
		sum += v
	}
	return sum
}

// dependencyComponent 依赖图的一个强连通分量；cyclic 表示成员之间依赖成环（含自己依赖自己）
type dependencyComponent struct {
	keys   []string
	cyclic bool
}

// dependencyOrder 把图上的实体分成强连通分量，按依赖先后排好：一个分量依赖的分量都排在它前面。
// 起点按键排序、分量内按键排序，顺序本身也确定；指向图外键的边不参与（读到的分为 0）。adjacency 是参与传播的边（依赖方 → 依赖）
func dependencyOrder(graph *aiops.DependencyGraph, adjacency map[string][]string) []dependencyComponent {
	keys := make([]string, 0, len(graph.Nodes))
	for key := range graph.Nodes {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	// Tarjan：一个分量在它能到达的分量都输出之后才输出，边是「依赖方 → 依赖」，正好是先依赖后依赖方
	index := make(map[string]int, len(keys))
	low := make(map[string]int, len(keys))
	onStack := make(map[string]bool, len(keys))
	var stack []string
	var out []dependencyComponent
	next := 0

	var visit func(key string)
	visit = func(key string) {
		index[key] = next
		low[key] = next
		next++
		stack = append(stack, key)
		onStack[key] = true
		selfLoop := false
		for _, dep := range adjacency[key] {
			if graph.Nodes[dep] == nil {
				continue
			}
			if dep == key {
				selfLoop = true
			}
			if _, seen := index[dep]; !seen {
				visit(dep)
				low[key] = min(low[key], low[dep])
			} else if onStack[dep] {
				low[key] = min(low[key], index[dep])
			}
		}
		if low[key] != index[key] {
			return
		}
		var members []string
		for {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[top] = false
			members = append(members, top)
			if top == key {
				break
			}
		}
		sort.Strings(members)
		out = append(out, dependencyComponent{keys: members, cyclic: len(members) > 1 || selfLoop})
	}
	for _, key := range keys {
		if _, seen := index[key]; !seen {
			visit(key)
		}
	}
	return out
}
