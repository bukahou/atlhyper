package baseline

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// startingInPlace StatefulSet 与 DaemonSet 里还在起的 Pod（键「命名空间/名字」）：有别的副本在接请求，它建出来还没到期限
// （这两种没有自己的发布期限，按 K8s 给 Deployment 的默认值）、还没就绪、正常地在起。滚动更新、扩容、节点维护时换到别的节点都是这样。
// 一个能接请求的都没有时不算：那是真的断着，计划内的另有判断
func startingInPlace(snap *cluster.ClusterSnapshot, at time.Time) map[string]bool {
	serving := map[string]bool{} // 工作负载 → 有别的副本在接请求
	for i := range snap.StatefulSets {
		s := &snap.StatefulSets[i].Summary
		serving[aiops.EntityKey(s.Namespace, "StatefulSet", s.Name)] = s.Available > 0
	}
	for i := range snap.DaemonSets {
		d := &snap.DaemonSets[i].Summary
		serving[aiops.EntityKey(d.Namespace, "DaemonSet", d.Name)] = d.NumberAvailable > 0
	}
	out := map[string]bool{}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if serving[aiops.EntityKey(p.Summary.Namespace, p.Summary.OwnerKind, p.Summary.OwnerName)] && !podIsReady(p) &&
			at.Sub(p.Summary.CreatedAt) < cluster.DefaultProgressDeadline && comingUp(p) {
			out[p.Summary.Namespace+"/"+p.Summary.Name] = true
		}
	}
	return out
}
