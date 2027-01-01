// atlhyper_master_v2/aiops/correlator/logs_edges.go
// 日志汇总节点（logs/global）到「此刻错误日志明显变多的服务」的边：集群级的错误日志激增经它们沿依赖方向走到源头
package correlator

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// EdgeLogsFrom logs/global → 服务：集群的错误日志里有一部分来自这个服务（方向与依赖相同：日志汇总的异常取决于它）
const EdgeLogsFrom = "logs_from"

// LogsGlobalKey 日志汇总的虚拟实体
var LogsGlobalKey = aiops.EntityKey(aiops.ClusterScope, "logs", "global")

// WithLogSources 在依赖图上加 logs/global → 各服务的边，返回加过边的一份（节点表与原图共用，只读）；
// 原图不改（它还供评分、拓扑页与图快照用）。图里没有 logs/global（快照没带日志概要）、服务不在图上、
// 一个服务都没有时原样返回
func WithLogSources(g *aiops.DependencyGraph, services []string) *aiops.DependencyGraph {
	if g == nil || g.Nodes[LogsGlobalKey] == nil {
		return g
	}
	var added []*aiops.GraphEdge
	for _, key := range services {
		if key == LogsGlobalKey || g.Nodes[key] == nil {
			continue
		}
		added = append(added, &aiops.GraphEdge{From: LogsGlobalKey, To: key, Type: EdgeLogsFrom, Weight: 1.0})
	}
	return WithEdges(g, added)
}

// WithoutEdges 去掉 drop 认出的边的一份（节点表与原图共用，只读）；一条都没去掉时原样返回
func WithoutEdges(g *aiops.DependencyGraph, drop func(*aiops.GraphEdge) bool) *aiops.DependencyGraph {
	if g == nil || !slices.ContainsFunc(g.Edges, drop) {
		return g
	}
	out := &aiops.DependencyGraph{ClusterID: g.ClusterID, Nodes: g.Nodes, UpdatedAt: g.UpdatedAt}
	out.Edges = slices.DeleteFunc(slices.Clone(g.Edges), drop)
	out.RebuildIndex()
	return out
}

// WithEdges 加上这几条边的一份（节点表与原图共用，只读）；两头有一头不在图上的不加，一条都没加时原样返回
func WithEdges(g *aiops.DependencyGraph, added []*aiops.GraphEdge) *aiops.DependencyGraph {
	if g == nil {
		return g
	}
	added = slices.DeleteFunc(added, func(e *aiops.GraphEdge) bool { return g.Nodes[e.From] == nil || g.Nodes[e.To] == nil })
	if len(added) == 0 {
		return g
	}
	out := &aiops.DependencyGraph{ClusterID: g.ClusterID, Nodes: g.Nodes, UpdatedAt: g.UpdatedAt}
	out.Edges = make([]*aiops.GraphEdge, 0, len(g.Edges)+len(added))
	out.Edges = append(append(out.Edges, g.Edges...), added...)
	out.RebuildIndex()
	return out
}
