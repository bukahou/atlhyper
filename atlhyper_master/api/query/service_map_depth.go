package query

import (
	"sort"

	"AtlHyper/model_v3/apm"
)

// maxAppDepth 业务层最多分几列，更深的归到最后一列（列太多时图会被压得看不清）
const maxAppDepth = 4

// appDepths 业务服务排在业务层的第几列（从 1 起）：按调用关系的最长链分层，调用方在左、被调方在右。
// 只算业务服务之间的调用；fromEdge 是网关与前端直接调用的业务服务。
// 成环的边：先从 fromEdge、再从没有业务服务调用的、最后从剩下的（只在环里的）按 ID 顺序深搜，指回搜索路径上的边不算
func appDepths(app map[string]bool, edges []apm.TopologyEdge, fromEdge map[string]bool) map[string]int {
	callees := map[string][]string{}
	hasCaller := map[string]bool{}
	for _, e := range edges {
		if app[e.Source] && app[e.Target] && e.Source != e.Target {
			callees[e.Source] = append(callees[e.Source], e.Target)
			hasCaller[e.Target] = true
		}
	}
	ids := make([]string, 0, len(app))
	for id := range app {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		sort.Strings(callees[id])
	}

	// 深搜找成环的边，同时记下去掉这些边后的拓扑序（后序的逆序）
	const (
		unseen = iota
		onPath
		done
	)
	state := map[string]int{}
	back := map[[2]string]bool{}
	var order []string
	var visit func(id string)
	visit = func(id string) {
		state[id] = onPath
		for _, c := range callees[id] {
			switch state[c] {
			case onPath:
				back[[2]string{id, c}] = true
			case unseen:
				visit(c)
			}
		}
		state[id] = done
		order = append(order, id)
	}
	for _, pass := range []func(string) bool{
		func(id string) bool { return fromEdge[id] },
		func(id string) bool { return !hasCaller[id] },
		func(string) bool { return true },
	} {
		for _, id := range ids {
			if state[id] == unseen && pass(id) {
				visit(id)
			}
		}
	}

	depth := make(map[string]int, len(ids))
	for i := len(order) - 1; i >= 0; i-- {
		id := order[i]
		if depth[id] == 0 {
			depth[id] = 1
		}
		for _, c := range callees[id] {
			if !back[[2]string{id, c}] && depth[id]+1 > depth[c] {
				depth[c] = depth[id] + 1
			}
		}
	}
	for id, d := range depth {
		depth[id] = min(d, maxAppDepth)
	}
	return depth
}
