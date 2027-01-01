// causal_tree.go 以一个实体为中心的因果树：往上下游找，只留有异常指标的。

package core

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// buildCausalTree 以查询实体为中心，利用依赖图构建因果树
// 上游：谁指向我（reverse adjacency），下游：我指向谁（adjacency）
// 总深度 ≤ 2（邻居 + 邻居的邻居），仅包含有异常指标的实体
func (e *engine) buildCausalTree(clusterID, entityKey string) []*aiops.CausalTreeNode {
	graph := e.corr.GetGraph(clusterID)
	if graph == nil {
		return nil
	}

	// 构建实体 → 异常指标索引
	anomalyIndex := make(map[string][]*aiops.AnomalyResult)
	e.anomalyMu.RLock()
	for _, a := range e.anomalyCache[clusterID] {
		if a.IsAnomaly {
			anomalyIndex[a.EntityKey] = append(anomalyIndex[a.EntityKey], a)
		}
	}
	e.anomalyMu.RUnlock()

	// 获取边类型索引：from|to → edgeType（只取在用的边，与下面的邻接表一致）
	edgeTypeIndex := make(map[string]string)
	for _, edge := range graph.Edges {
		if edge.InUse() {
			edgeTypeIndex[edge.From+"|"+edge.To] = edge.Type
		}
	}

	entityRiskMap := e.scorer.GetEntityRiskMap(clusterID)

	// 辅助函数：为邻居创建节点
	buildNode := func(neighborKey, edgeType, direction string, depth int) *aiops.CausalTreeNode {
		metrics := anomalyIndex[neighborKey]
		if len(metrics) == 0 && depth > 0 {
			return nil // 非直接邻居且无异常则跳过
		}

		node := &aiops.CausalTreeNode{
			EntityKey:  neighborKey,
			EntityType: aiops.ExtractEntityType(neighborKey),
			EdgeType:   edgeType,
			Direction:  direction,
			Metrics:    metrics,
		}
		if r := entityRiskMap[neighborKey]; r != nil {
			node.RFinal = r.RFinal
		}
		return node
	}

	// 两个方向各自的邻居（去重、按键排好）：上游 = 谁指向它，下游 = 它指向谁
	type direction struct {
		name      string
		neighbors map[string][]string
		edgeKey   func(near, far string) string // near 与更远一层 far 之间那条边在 edgeTypeIndex 里的键
	}
	dirs := []direction{
		{"upstream", graph.Reverse(), func(near, far string) string { return far + "|" + near }},
		{"downstream", graph.Adjacency(), func(near, far string) string { return near + "|" + far }},
	}
	neighborsOf := func(index map[string][]string, key string) []string {
		out := slices.Clone(index[key])
		slices.Sort(out)
		return slices.Compact(out)
	}
	// 先登记两个方向的全部直连（直连的不再出现在第二层；互相调用的对方上下游各列一次），再扩第二层
	shown := map[string]bool{entityKey: true}
	for _, d := range dirs {
		for _, k := range neighborsOf(d.neighbors, entityKey) {
			shown[k] = true
		}
	}

	var result []*aiops.CausalTreeNode
	for _, d := range dirs {
		second := map[string]bool{}
		for _, near := range neighborsOf(d.neighbors, entityKey) {
			if near == entityKey {
				continue
			}
			node := buildNode(near, edgeTypeIndex[d.edgeKey(entityKey, near)], d.name, 0)
			if node == nil {
				continue
			}
			for _, far := range neighborsOf(d.neighbors, near) {
				if shown[far] || second[far] {
					continue
				}
				second[far] = true
				if child := buildNode(far, edgeTypeIndex[d.edgeKey(near, far)], d.name, 1); child != nil {
					node.Children = append(node.Children, child)
				}
			}
			result = append(result, node)
		}
	}

	return result
}
