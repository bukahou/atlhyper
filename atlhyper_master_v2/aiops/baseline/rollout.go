package baseline

import (
	"strconv"

	"AtlHyper/model_v3/cluster"
)

// statefulSetRevisionLabel StatefulSet 控制器给 Pod 打的版本标签（与状态里的 currentRevision / updateRevision 同一套取值）
const statefulSetRevisionLabel = "controller-revision-hash"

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
	// Deployment 名下各 ReplicaSet 的版本号，与每个 Deployment 的最新版本号
	type rsRef struct {
		deployment string
		revision   int
	}
	rsOf := map[string]rsRef{}
	newest := map[string]int{}
	for i := range snap.ReplicaSets {
		rs := &snap.ReplicaSets[i]
		if rs.OwnerKind != "Deployment" {
			continue
		}
		rev, err := strconv.Atoi(rs.Revision)
		if err != nil {
			continue
		}
		deployment := rs.Namespace + "/" + rs.OwnerName
		rsOf[rs.Namespace+"/"+rs.Name] = rsRef{deployment: deployment, revision: rev}
		if rev > newest[deployment] {
			newest[deployment] = rev
		}
	}
	// 滚动中的 StatefulSet → 新版本号
	updating := map[string]string{}
	for i := range snap.StatefulSets {
		s := &snap.StatefulSets[i]
		if s.Spec.UpdateStrategy != nil && s.Spec.UpdateStrategy.Type == "OnDelete" {
			continue
		}
		if st := s.Status; st.UpdateRevision != "" && st.CurrentRevision != "" && st.CurrentRevision != st.UpdateRevision {
			updating[s.Summary.Namespace+"/"+s.Summary.Name] = st.UpdateRevision
		}
	}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		key := p.Summary.Namespace + "/" + p.Summary.Name
		owner := p.Summary.Namespace + "/" + p.Summary.OwnerName
		switch p.Summary.OwnerKind {
		case "ReplicaSet":
			if ref, ok := rsOf[owner]; ok && ref.revision < newest[ref.deployment] {
				out[key] = true
			}
		case "StatefulSet":
			if rev, ok := updating[owner]; ok && p.Labels[statefulSetRevisionLabel] != "" && p.Labels[statefulSetRevisionLabel] != rev {
				out[key] = true
			}
		}
	}
	return out
}
