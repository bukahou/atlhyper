package core

import (
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/correlator"
	"AtlHyper/model_v3/cluster"
)

// ended_pods.go 已经跑完或被赶走的 Pod：对象会一直留着、还写着原来的节点，工作负载其实早就搬走了。归组时过一会儿就不再拿它当在那台节点上

// endedPods 各集群结束了的 Pod（实体键）与第一次看到它结束的时刻
type endedPods struct {
	mu       sync.Mutex
	clusters map[string]map[string]time.Time
}

func (p *endedPods) observe(clusterID string, snap *cluster.ClusterSnapshot, now time.Time) {
	if snap == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	before, next := p.clusters[clusterID], map[string]time.Time{}
	for i := range snap.Pods {
		pod := &snap.Pods[i]
		if !pod.IsFailed() && !pod.IsSucceeded() {
			continue
		}
		key := aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name)
		next[key] = now
		if seen, ok := before[key]; ok {
			next[key] = seen
		}
	}
	if p.clusters == nil {
		p.clusters = map[string]map[string]time.Time{}
	}
	p.clusters[clusterID] = next
}

// leaveNodes 结束了 aiops.RootLongBefore 以上的，去掉它在哪台节点上（只用在归并的这一份图上）：
// 刚结束的留着 —— 被节点赶走、搬到别处要断一会儿，那一起该归到节点下面
func (p *endedPods) leaveNodes(clusterID string, graph *aiops.DependencyGraph, now time.Time) *aiops.DependencyGraph {
	p.mu.Lock()
	defer p.mu.Unlock()
	ended := p.clusters[clusterID]
	return correlator.WithoutEdges(graph, func(edge *aiops.GraphEdge) bool {
		at, ok := ended[edge.From]
		return ok && edge.Type == "runs_on" && now.Sub(at) >= aiops.RootLongBefore
	})
}
