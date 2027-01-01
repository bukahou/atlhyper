package cluster

import "strconv"

// StatefulSetRevisionLabel StatefulSet / DaemonSet 控制器给 Pod 打的版本标签（与 StatefulSet 状态里的 currentRevision / updateRevision 同一套取值）
const StatefulSetRevisionLabel = "controller-revision-hash"

// updateOnDelete 更新方式：控制器不自己换 Pod，等人删
const updateOnDelete = "OnDelete"

// RevisionNumber Deployment 写在 ReplicaSet 上的版本号；不是 Deployment 的、或旧版 Agent 不报时 ok = false
func (rs *ReplicaSet) RevisionNumber() (int, bool) {
	if rs.OwnerKind != "Deployment" {
		return 0, false
	}
	n, err := strconv.Atoi(rs.Revision)
	return n, err == nil
}

// NewestReplicaSets 每个 Deployment（「命名空间/名字」）名下版本号最大的 ReplicaSet：它现在要跑的那一版。
// 回滚会复用旧的 ReplicaSet 并给它新的版本号，所以按版本号认，不按创建时刻。认不出版本号的不在里面
func (s *ClusterSnapshot) NewestReplicaSets() map[string]*ReplicaSet {
	out := map[string]*ReplicaSet{}
	for i := range s.ReplicaSets {
		rs := &s.ReplicaSets[i]
		rev, ok := rs.RevisionNumber()
		if !ok {
			continue
		}
		key := rs.Namespace + "/" + rs.OwnerName
		if cur, seen := out[key]; seen {
			if have, _ := cur.RevisionNumber(); have >= rev {
				continue
			}
		}
		out[key] = rs
	}
	return out
}

// RollingTo StatefulSet 正在换到的版本（currentRevision ≠ updateRevision）；没在换、或更新方式是 OnDelete（不会自己换 Pod）时为空串。
// 设了 partition 的（先只换序号大的几个）换够了就停在那里，两个版本一直并存：不算在换
func (s *StatefulSet) RollingTo() string {
	if s.Spec.UpdateStrategy != nil && s.Spec.UpdateStrategy.Type == updateOnDelete {
		return ""
	}
	if u := s.Spec.UpdateStrategy; u != nil && u.Partition != nil && *u.Partition > 0 && s.Status.UpdatedReplicas >= s.Summary.Replicas-*u.Partition {
		return ""
	}
	if st := s.Status; st.UpdateRevision != "" && st.CurrentRevision != "" && st.CurrentRevision != st.UpdateRevision {
		return st.UpdateRevision
	}
	return ""
}
