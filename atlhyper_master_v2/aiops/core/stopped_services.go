package core

import (
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// stopped_services.go 人停掉的服务：背后的工作负载期望数是 0，或者已经删掉。没有请求是应该的，不算请求少了。
// 停掉之后一个 Pod 都没有，从快照里看不出服务背后是谁，所以记着；期望数不是 0 而 Pod 一个都没有的（配额、准入拒绝）不算停掉

// behindKeep 一个服务背后没有 Pod 之后记多久：比「平时」回看的 7 天长，过了平时也没有请求了
const behindKeep = 8 * 24 * time.Hour

// behindServices 各集群各服务背后的工作负载
type behindServices struct {
	mu       sync.Mutex
	clusters map[string]map[string]*behindService // 集群 → 服务实体键
}

type behindService struct {
	workloads []string // 最近一次有 Pod 时，它们属于哪几个工作负载（主体键）
	seen      time.Time
	stopped   bool
	// emptiedAt 最近一次看到这些工作负载都还在、期望数全是 0 的时刻（删掉的不算：路由还指着它，可能是误删）
	emptiedAt time.Time
}

// observe 收下一份快照，返回这一刻停着的服务。pods 是各服务背后的 Pod（实体键），subjects 是实体 → 主体
func (b *behindServices) observe(clusterID string, snap *cluster.ClusterSnapshot, pods map[string][]string, subjects map[string]string, now time.Time) map[string]bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	services := b.clusters[clusterID]
	if services == nil {
		services = map[string]*behindService{}
		if b.clusters == nil {
			b.clusters = map[string]map[string]*behindService{}
		}
		b.clusters[clusterID] = services
	}
	for service, keys := range pods {
		var workloads []string
		for _, key := range keys {
			if w, ok := subjects[key]; ok {
				workloads = append(workloads, w)
			}
		}
		if len(workloads) > 0 {
			slices.Sort(workloads)
			one := services[service]
			if one == nil {
				one = &behindService{}
				services[service] = one
			}
			one.workloads, one.seen = slices.Compact(workloads), now
		}
	}
	stopped, desired := map[string]bool{}, desiredReplicas(snap)
	for service, one := range services {
		if now.Sub(one.seen) > behindKeep {
			delete(services, service)
			continue
		}
		one.stopped = !slices.ContainsFunc(one.workloads, func(w string) bool {
			_, kind, _ := aiops.SplitEntityKey(w)
			counts, collected := desired[kind]
			if !collected { // 这一类没采到：照上一次的；不是这三类的（Job、自定义资源管的）看不出来，不算停
				return !one.stopped
			}
			return counts[w] > 0
		})
		if one.stopped {
			stopped[service] = true
		}
		if !slices.ContainsFunc(one.workloads, func(w string) bool {
			_, kind, _ := aiops.SplitEntityKey(w)
			count, there := desired[kind][w]
			return !there || count > 0
		}) {
			one.emptiedAt = now
		}
	}
	return stopped
}

// refillsWithin 从 0 开回来之后这么久以内，新 Pod 还在起来：从外面打不开不算
const refillsWithin = 5 * time.Minute

// emptied 这个服务被人缩到了 0，或刚从 0 开回来
func (b *behindServices) emptied(clusterID, service string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	one := b.clusters[clusterID][service]
	return one != nil && !one.emptiedAt.IsZero() && now.Sub(one.emptiedAt) <= refillsWithin
}

// EntryEmptied 这个对外入口后面的服务全被人缩到了 0（或刚开回来）：从外面打不开是应该的。满足 alertcond.EmptiedEntries
func (e *engine) EntryEmptied(clusterID, ingressKey string) bool {
	graph, backed := e.corr.GetGraph(clusterID), false
	if graph == nil { // 一份快照都还没收到
		return false
	}
	for _, edge := range graph.Edges {
		if edge.Type != "routes_to" || edge.From != ingressKey {
			continue
		}
		if !e.behind.emptied(clusterID, edge.To, e.clockNow()) {
			return false
		}
		backed = true
	}
	return backed
}

// withoutPods 背后的工作负载要几个副本、却一个 Pod 都没有的服务（工作负载自己另开一起，见 no_pods.go）；人停掉的不在内
func (b *behindServices) withoutPods(clusterID string, stopped map[string]bool, subjects map[string]string) map[string]bool {
	owning := map[string]bool{} // 有 Pod 的主体
	for entity, owner := range subjects {
		if _, kind, _ := aiops.SplitEntityKey(entity); kind == "pod" {
			owning[owner] = true
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[string]bool{}
	for service, one := range b.clusters[clusterID] {
		if !stopped[service] && !slices.ContainsFunc(one.workloads, func(w string) bool { return owning[w] }) {
			out[service] = true
		}
	}
	return out
}

// desiredReplicas 三类工作负载各要几个副本：种类 → 主体键 → 个数。没采到的种类不在里面
func desiredReplicas(snap *cluster.ClusterSnapshot) map[string]map[string]int32 {
	out := map[string]map[string]int32{}
	if snap.WorkloadsCollected("Deployment") {
		counts := map[string]int32{}
		for i := range snap.Deployments {
			s := &snap.Deployments[i].Summary
			counts[aiops.EntityKey(s.Namespace, "deployment", s.Name)] = s.Replicas
		}
		out["deployment"] = counts
	}
	if snap.WorkloadsCollected("StatefulSet") {
		counts := map[string]int32{}
		for i := range snap.StatefulSets {
			s := &snap.StatefulSets[i].Summary
			counts[aiops.EntityKey(s.Namespace, "statefulset", s.Name)] = s.Replicas
		}
		out["statefulset"] = counts
	}
	if snap.WorkloadsCollected("DaemonSet") {
		counts := map[string]int32{}
		for i := range snap.DaemonSets {
			s := &snap.DaemonSets[i].Summary
			counts[aiops.EntityKey(s.Namespace, "daemonset", s.Name)] = 1 // 要几个看有几台节点，在就不算停
		}
		out["daemonset"] = counts
	}
	return out
}
