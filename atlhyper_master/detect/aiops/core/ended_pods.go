package core

import (
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// ended_pods.go 已经跑完或被赶走的 Pod：对象会一直留着、还写着原来的节点。工作负载的毛病只是它留下的，照旧归在节点下面；
// 过了一刻钟、别处接替它的 Pod 自己又没就绪的，是另一回事了：归组时不再拿它当在那台节点上

// settledIn 建出来这么久还没就绪、或又不就绪了才算它自己的毛病；刚搬过来的正在起
const settledIn = 5 * time.Minute

// endedPods 各集群结束了的 Pod（实体键）
type endedPods struct {
	mu       sync.Mutex
	clusters map[string]map[string]endedPod
}

type endedPod struct {
	at   time.Time // 第一次看到它结束
	left bool      // 接替它的在别处出了自己的毛病；记下就不改，反复崩的一会儿就绪一会儿不就绪
}

// observe 收下一份快照；subjects 是实体 → 主体
func (p *endedPods) observe(clusterID string, snap *cluster.ClusterSnapshot, subjects map[string]string, now time.Time) {
	if snap == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	before, next := p.clusters[clusterID], map[string]endedPod{}
	troubled := map[string]bool{}
	for i := range snap.Pods {
		pod := &snap.Pods[i]
		key := aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name)
		if !pod.IsFailed() && !pod.IsSucceeded() {
			troubled[subjects[key]] = troubled[subjects[key]] || !pod.IsReady() && pod.Summary.DeletionTimestamp == nil && now.Sub(pod.Summary.CreatedAt) >= settledIn
			continue
		}
		one, ok := before[key]
		if !ok {
			one.at = now
		}
		next[key] = one
	}
	for key, one := range next {
		if subject, ok := subjects[key]; ok && troubled[subject] && now.Sub(one.at) >= aiops.RootLongBefore {
			one.left = true
			next[key] = one
		}
	}
	if p.clusters == nil {
		p.clusters = map[string]map[string]endedPod{}
	}
	p.clusters[clusterID] = next
}

// leaveNodes 去掉这样的 Pod 在哪台节点上（只用在归并的这一份图上）
func (p *endedPods) leaveNodes(clusterID string, graph *aiops.DependencyGraph) *aiops.DependencyGraph {
	p.mu.Lock()
	defer p.mu.Unlock()
	ended := p.clusters[clusterID]
	return correlator.WithoutEdges(graph, func(edge *aiops.GraphEdge) bool { return edge.Type == "runs_on" && ended[edge.From].left })
}
