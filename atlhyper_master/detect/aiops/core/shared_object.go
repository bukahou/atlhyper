package core

import (
	"cmp"
	"context"
	"slices"

	"AtlHyper/atlhyper_master/detect/aiops/blame"
	"AtlHyper/atlhyper_master/detect/aiops/onecause"
	"AtlHyper/atlhyper_master/services/callgraph"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// shared_object.go 同一分钟一起坏的几处有什么共同的：只说看得见的事实，不当成源头

// sharedBy 这几起都和哪一处有关：都调用同一个数据库、外部地址或服务，都在同一台节点上，刚在同一个命名空间里一起发布过，都在同一个命名空间里。
// 前面的说得出就不说后面的；都没有为 nil
func (e *engine) sharedBy(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot, subjects map[string]string, inside []onecause.Incident) *aiops.SharedObject {
	if len(inside) < 2 {
		return nil
	}
	if found := e.sharedCallee(clusterID, snap, subjects, inside); found != nil {
		return found
	}
	if node := sharedNode(snap, subjects, inside); node != "" {
		return &aiops.SharedObject{Kind: aiops.SharedNode, Name: node}
	}
	namespace, _, _ := aiops.SplitEntityKey(inside[0].Object)
	released := true
	for _, inc := range inside {
		if ns, _, _ := aiops.SplitEntityKey(inc.Object); ns != namespace {
			return nil
		}
		released = released && !e.askOneCause(ctx, clusterID, inc).releasedAt.IsZero()
	}
	kind := aiops.SharedNamespace
	if released {
		kind = aiops.SharedRelease
	}
	return &aiops.SharedObject{Kind: kind, Name: namespace}
}

// sharedCallee 每一处都调用着的那一个（最近 15 分钟的调用；数据库先说，再是外部地址、服务；同一种里取调用最多的）
func (e *engine) sharedCallee(clusterID string, snap *cluster.ClusterSnapshot, subjects map[string]string, inside []onecause.Incident) *aiops.SharedObject {
	if snap == nil || snap.OTel == nil || snap.OTel.APMTopology == nil {
		return nil
	}
	calls, graph, databases := callgraph.Build(snap, snap.OTel.APMTopology), e.corr.GetGraph(clusterID), blame.DatabasesOf(snap.OTel.APMTopology)
	type callee struct {
		kind, namespace, name string
		place                 blame.Place // 数据库是哪一处：拓扑里库名相同的是一个节点，靠它分开
	}
	total, by := map[callee]int64{}, map[callee]int{}
	for _, inc := range inside {
		mine := aiops.ServiceNodeIDSet{}
		for _, edge := range graph.Edges { // 这个工作负载背后的服务
			if edge.Type == "selects" && (subjects[edge.To] == inc.Object || edge.To == inc.Object) {
				mine.AddKey(edge.From)
			}
		}
		mine.AddKey(inc.Subject)
		seen := map[callee]bool{}
		for _, edge := range slices.Concat(calls.Edges, calls.External) {
			if !mine.Has(edge.Source) {
				continue
			}
			list := []callee{{kind: edge.Kind, namespace: edge.TargetNamespace, name: edge.TargetName}}
			if edge.Kind == callgraph.KindDatabase {
				list = nil
				for _, p := range databases.CalledBy(edge.Source, edge.Target) {
					list = append(list, callee{kind: edge.Kind, name: p.Name, place: p})
				}
			}
			for _, c := range list {
				total[c] += edge.Calls
				if !seen[c] {
					seen[c] = true
					by[c]++
				}
			}
		}
	}
	rank := map[string]int{callgraph.KindDatabase: 0, callgraph.KindExternal: 1, callgraph.KindService: 2}
	var best *callee
	for c, n := range by {
		if n < len(inside) {
			continue
		}
		if best == nil || rank[c.kind] < rank[best.kind] || rank[c.kind] == rank[best.kind] && (total[c] > total[*best] || total[c] == total[*best] && cmp.Or(cmp.Compare(c.name, best.name), blame.ComparePlaces(c.place, best.place)) < 0) {
			best = &c
		}
	}
	if best == nil {
		return nil
	}
	return &aiops.SharedObject{Kind: best.kind, Namespace: best.namespace, Name: best.name, Address: databases.AddressToSay(best.place)}
}

// sharedNode 几处的 Pod 都在同一台节点上：是哪一台；集群只有一台、有一处不在那台上、或分在几台上的为空串
func sharedNode(snap *cluster.ClusterSnapshot, subjects map[string]string, inside []onecause.Incident) string {
	if snap == nil || len(snap.Nodes) < 2 {
		return ""
	}
	on := map[string]string{} // 对象 → 它在哪台；分在几台上的为「|」
	for i := range snap.Pods {
		s := &snap.Pods[i].Summary
		key := aiops.EntityKey(s.Namespace, "pod", s.Name)
		if owner, ok := subjects[key]; ok {
			key = owner
		}
		if had, ok := on[key]; ok && had != s.NodeName {
			on[key] = "|"
		} else {
			on[key] = s.NodeName
		}
	}
	node := on[inside[0].Object]
	for _, inc := range inside {
		if on[inc.Object] != node {
			return ""
		}
	}
	if node == "|" {
		return ""
	}
	return node
}
