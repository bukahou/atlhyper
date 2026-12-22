package cluster

import (
	"slices"
	"time"
)

// Pod、三类工作负载与 ReplicaSet 在 StaleKinds 里的名字（与 Agent 采集器的类别名一致）
const (
	StaleKindPods         = "pods"
	StaleKindDeployments  = "deployments"
	StaleKindStatefulSets = "statefulsets"
	StaleKindDaemonSets   = "daemonsets"
	StaleKindReplicaSets  = "replicasets"
)

// SnapshotStaleAfter 整份快照多久没更新算断了：Agent 默认 10 秒推一次，两分钟（约 12 轮）没有新的只能是停推或连不上。
// 页面的 K8s 新鲜度与方案观察共用这一个阈值
const SnapshotStaleAfter = 2 * time.Minute

// workloadStaleKinds 工作负载类型 → 采集器类别名
var workloadStaleKinds = map[string]string{"Deployment": StaleKindDeployments, "StatefulSet": StaleKindStatefulSets, "DaemonSet": StaleKindDaemonSets}

// collected 这一类这一轮采到了：不在 StaleKinds 里
func (s *ClusterSnapshot) collected(staleKind string) bool {
	return !slices.ContainsFunc(s.StaleKinds, func(k StaleKind) bool { return k.Kind == staleKind })
}

// StaleAt 到 now 这份快照是不是已经太旧（超过 SnapshotStaleAfter 没有新的）：Agent 停推后旧快照会在 Master 里留到离线清理为止，
// 期间各类都不在 StaleKinds 里，只能按取的时刻认。没有取的时刻时不按新旧判
func (s *ClusterSnapshot) StaleAt(now time.Time) bool {
	return !s.FetchedAt.IsZero() && now.Sub(s.FetchedAt) > SnapshotStaleAfter
}

// WorkloadsCollected 这份快照里这一类工作负载（Deployment / StatefulSet / DaemonSet）是这一轮采到的：不在 StaleKinds 里。
// 没采到时列表是上一轮沿用的或空的，拿它判「对象在不在」会误判；不认得的类型返回 false
func (s *ClusterSnapshot) WorkloadsCollected(kind string) bool {
	staleKind, ok := workloadStaleKinds[kind]
	if !ok {
		return false
	}
	return s.collected(staleKind)
}

// ReplicaSetsCollected 这份快照里的 ReplicaSet（Deployment 的版本历史）是这一轮采到的：不在 StaleKinds 里。
// 没采到时列表是上一轮沿用的或空的，拿它判「历史里有没有别的镜像」会误判
func (s *ClusterSnapshot) ReplicaSetsCollected() bool {
	return s.collected(StaleKindReplicaSets)
}

// OwnedPodsCollected 主控 serviceresolve 的 PodsOwnedBy 用到的几类这一轮都采到了：Pod；Deployment 的 Pod 经 ReplicaSet 归属（见 PodsOwnedBy），还要 ReplicaSet。
// 没采到时名下的 Pod 是沿用上一轮的或空的，拿它数容器结束记录会漏数或数成零
func (s *ClusterSnapshot) OwnedPodsCollected(ownerKind string) bool {
	if !s.collected(StaleKindPods) {
		return false
	}
	return ownerKind != "Deployment" || s.ReplicaSetsCollected()
}
