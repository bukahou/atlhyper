package cluster

import "slices"

// 三类工作负载与 ReplicaSet 在 StaleKinds 里的名字（与 Agent 采集器的类别名一致）
const (
	StaleKindDeployments  = "deployments"
	StaleKindStatefulSets = "statefulsets"
	StaleKindDaemonSets   = "daemonsets"
	StaleKindReplicaSets  = "replicasets"
)

// workloadStaleKinds 工作负载类型 → 采集器类别名
var workloadStaleKinds = map[string]string{"Deployment": StaleKindDeployments, "StatefulSet": StaleKindStatefulSets, "DaemonSet": StaleKindDaemonSets}

// WorkloadsCollected 这份快照里这一类工作负载（Deployment / StatefulSet / DaemonSet）是这一轮采到的：不在 StaleKinds 里。
// 没采到时列表是上一轮沿用的或空的，拿它判「对象在不在」会误判；不认得的类型返回 false
func (s *ClusterSnapshot) WorkloadsCollected(kind string) bool {
	staleKind, ok := workloadStaleKinds[kind]
	if !ok {
		return false
	}
	return !slices.ContainsFunc(s.StaleKinds, func(k StaleKind) bool { return k.Kind == staleKind })
}

// ReplicaSetsCollected 这份快照里的 ReplicaSet（Deployment 的版本历史）是这一轮采到的：不在 StaleKinds 里。
// 没采到时列表是上一轮沿用的或空的，拿它判「历史里有没有别的镜像」会误判
func (s *ClusterSnapshot) ReplicaSetsCollected() bool {
	return !slices.ContainsFunc(s.StaleKinds, func(k StaleKind) bool { return k.Kind == StaleKindReplicaSets })
}
