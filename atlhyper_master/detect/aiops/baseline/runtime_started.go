package baseline

import (
	"time"

	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// runtimeSettles 刚起来的这么久里，协程数、堆和平时不一样是常事：从零涨上来，启动时又一下子读进很多；
// 换版时新旧两个 Pod 合在一起数，是平时的一倍
const runtimeSettles = 10 * time.Minute

// justStarted 一个服务有没有 Pod 刚起来（建出来、或容器退出过又起来）不到 runtimeSettles；时刻用快照的，没有时用 at
func justStarted(snap *cluster.ClusterSnapshot, at time.Time) func(namespace, service string) bool {
	if !snap.FetchedAt.IsZero() {
		at = snap.FetchedAt
	}
	recent := map[string]bool{}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		started := p.Summary.CreatedAt
		for j := range p.Containers {
			if exited, err := time.Parse(time.RFC3339, p.Containers[j].LastTerminationTime); err == nil && exited.After(started) {
				started = exited
			}
		}
		if !started.IsZero() && at.Sub(started) < runtimeSettles {
			recent[p.Summary.Namespace+"/"+p.Summary.Name] = true
		}
	}
	if len(recent) == 0 {
		return func(string, string) bool { return false }
	}
	resolver := serviceresolve.Of(snap).ForMany()
	return func(namespace, service string) bool {
		for _, p := range resolver.ServicePods(namespace, service) {
			if recent[p.Summary.Namespace+"/"+p.Summary.Name] {
				return true
			}
		}
		return false
	}
}
