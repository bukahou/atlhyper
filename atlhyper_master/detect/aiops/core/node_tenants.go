package core

import (
	"maps"
	"slices"
	"sync"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/nodedown"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// node_tenants.go 节点出事时上面有谁：Pod 搬走、重建到别的节点之后，依赖图里看不出它们原来在这台节点上，
// 过几分钟才开的事件就归不到节点那一起下面。节点出着事的这一段里，照出事那一刻的算

// nodeTenants 各集群各节点上有哪几个主体（工作负载、服务）
type nodeTenants struct {
	mu       sync.Mutex
	clusters map[string]map[string][]string // 集群 → 节点实体键 → 主体键
	moved    map[string]map[string][]string // 集群 → 正在出事的节点 → 原来在上面、现在不在了的主体
}

// observe 收下一份依赖图：没出事的节点记现在的，正在出事的留着出事之前记的
func (n *nodeTenants) observe(clusterID string, graph *aiops.DependencyGraph, subjects map[string]string, downs []nodedown.Episode) {
	if graph == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	before, on := n.clusters[clusterID], map[string]map[string]bool{}
	nodeOf := map[string]string{}
	add := func(node, subject string) {
		if on[node] == nil {
			on[node] = map[string]bool{}
		}
		on[node][subject] = true
	}
	for _, edge := range graph.Edges {
		if edge.Type == "runs_on" {
			nodeOf[edge.From] = edge.To
			if subject, ok := subjects[edge.From]; ok {
				add(edge.To, subject)
			}
		}
	}
	for _, edge := range graph.Edges {
		if node := nodeOf[edge.To]; edge.Type == "selects" && node != "" {
			add(node, edge.From)
		}
	}
	next := make(map[string][]string, len(on))
	for node, tenants := range on {
		next[node] = slices.Sorted(maps.Keys(tenants))
	}
	moved := map[string][]string{}
	for _, ep := range downs {
		node := aiops.EntityKey("", "node", ep.Node)
		if had, ok := before[node]; ok {
			moved[node] = slices.DeleteFunc(slices.Clone(had), func(subject string) bool { return on[node][subject] })
			next[node] = had
		}
	}
	if n.clusters == nil {
		n.clusters, n.moved = map[string]map[string][]string{}, map[string]map[string][]string{}
	}
	n.clusters[clusterID], n.moved[clusterID] = next, moved
}

// link 归组用的图加上「正在出事的节点上原来有、已经搬走的主体 → 节点」的边；members 是各主体现在的成员。
// 上面一个 Pod 都不剩的节点已经不在依赖图里，连同它一起补上
func (n *nodeTenants) link(clusterID string, graph *aiops.DependencyGraph, members map[string][]string) *aiops.DependencyGraph {
	n.mu.Lock()
	defer n.mu.Unlock()
	var edges []*aiops.GraphEdge
	for _, node := range slices.Sorted(maps.Keys(n.moved[clusterID])) {
		if graph.Nodes[node] == nil && len(n.moved[clusterID][node]) > 0 {
			with := *graph
			with.Nodes = maps.Clone(graph.Nodes)
			_, _, name := aiops.SplitEntityKey(node)
			with.AddNode(node, "node", aiops.ClusterScope, name, nil)
			graph, members[node] = &with, []string{node}
		}
		for _, subject := range n.moved[clusterID][node] {
			for _, member := range members[subject] {
				edges = append(edges, &aiops.GraphEdge{From: member, To: node, Type: "runs_on", Weight: 1})
			}
		}
	}
	return correlator.WithEdges(graph, edges)
}
