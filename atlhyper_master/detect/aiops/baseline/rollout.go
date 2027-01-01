package baseline

import "AtlHyper/model_v3/cluster"

// replacedPods 滚动更新中正在被换掉的 Pod（键「命名空间/名字」）：它们「没就绪」「没在运行」是滚动本身造成的，不算异常。
// 新旧都按控制器写下的版本认（⛔ 不看名字、不看文字）：
//   - Deployment：Pod 所属的 ReplicaSet 不是这个 Deployment 名下版本号最大的那个。状态里的 replicas 不算终止中的 Pod，
//     滚到最后一个旧 Pod 还在终止时状态已显示滚完，所以不再另看 updatedReplicas；旧版本的 Pod 只在滚动中与刚滚完时存在
//   - StatefulSet：状态里 currentRevision ≠ updateRevision（滚动中），Pod 的版本标签不是 updateRevision；
//     更新方式是 OnDelete 的不会自己换 Pod，不算
//   - DaemonSet：状态里没有新版本号，不认（照旧计）
//
// 认不出版本（旧版 Agent 不报 ReplicaSet 的版本号）时不算被替换
func replacedPods(snap *cluster.ClusterSnapshot) map[string]bool {
	out := map[string]bool{}
	if snap == nil {
		return out
	}
	// Deployment 名下各 ReplicaSet → 是不是旧版本（版本号比最新的那个小）
	newest := snap.NewestReplicaSets()
	old := map[string]bool{}
	for i := range snap.ReplicaSets {
		rs := &snap.ReplicaSets[i]
		if _, ok := rs.RevisionNumber(); ok && newest[rs.Namespace+"/"+rs.OwnerName].Name != rs.Name {
			old[rs.Namespace+"/"+rs.Name] = true
		}
	}
	// 滚动中的 StatefulSet → 新版本号
	updating := map[string]string{}
	for i := range snap.StatefulSets {
		s := &snap.StatefulSets[i]
		if to := s.RollingTo(); to != "" {
			updating[s.Summary.Namespace+"/"+s.Summary.Name] = to
		}
	}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		key := p.Summary.Namespace + "/" + p.Summary.Name
		owner := p.Summary.Namespace + "/" + p.Summary.OwnerName
		switch p.Summary.OwnerKind {
		case "ReplicaSet":
			if old[owner] {
				out[key] = true
			}
		case "StatefulSet":
			if rev, ok := updating[owner]; ok && p.Labels[cluster.StatefulSetRevisionLabel] != "" && p.Labels[cluster.StatefulSetRevisionLabel] != rev {
				out[key] = true
			}
		}
	}
	return out
}
