package changes

import (
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// recordedOwnerKinds 属主链上 AtlHyper 记变更的 K8s 类型：快照比对的发布、扩缩容记在 Deployment / StatefulSet / DaemonSet 上，
// Job 结束记在 Job 上，定时任务开始记在 CronJob 上（与 diffStates 一致）
var recordedOwnerKinds = map[string]bool{"Deployment": true, "StatefulSet": true, "DaemonSet": true, "Job": true, "CronJob": true}

// RecordsOwnerKind AtlHyper 记不记这种属主的变更（K8s Kind 原样）
func RecordsOwnerKind(kind string) bool { return recordedOwnerKinds[kind] }

// PodScope 查一个 Pod 的变更要看哪些对象（按它的属主链）
type PodScope struct {
	// Owners 属主链（从近到远）；Pod 没有属主时为空
	Owners []cluster.OwnerRef
	// Keys 要查的变更对象键：Pod 自己（AtlHyper 下发的操作记在 Pod 上）+ 属主链上 AtlHyper 记变更的 + 所在的节点（重启、封锁记在节点上）
	Keys []string
	// Unrecorded 属主链的顶端是 AtlHyper 不记录变更的对象（自定义资源、不属于 Deployment 的 ReplicaSet 等）时为它；
	// 这时这个 Pod 模板、副本数之类的改动没有记录，「没查到」不等于「没有变更」
	Unrecorded *cluster.OwnerRef
}

// Custom 不记录变更的那一环是不是自定义资源
func (s PodScope) Custom() bool {
	return s.Unrecorded != nil && !cluster.IsBuiltinKind(s.Unrecorded.Kind)
}

// Top 属主链的顶端（管这个 Pod 的那个对象）；没有属主为 nil
func (s PodScope) Top() *cluster.OwnerRef {
	if len(s.Owners) == 0 {
		return nil
	}
	top := s.Owners[len(s.Owners)-1]
	return &top
}

// PodScopeOf 按快照认一个 Pod 的属主链与要查的对象；没有快照或快照里没有这个 Pod 时 ok 为假
func PodScopeOf(snap *cluster.ClusterSnapshot, namespace, name string) (PodScope, bool) {
	if snap == nil {
		return PodScope{}, false
	}
	owners, found := snap.PodOwnerChain(namespace, name)
	if !found {
		return PodScope{}, false
	}
	s := PodScope{Owners: owners, Keys: []string{aiops.EntityKey(namespace, "pod", name)}}
	for _, o := range owners {
		if RecordsOwnerKind(o.Kind) {
			s.Keys = append(s.Keys, aiops.EntityKey(namespace, strings.ToLower(o.Kind), o.Name))
		}
	}
	if node := podNode(snap, namespace, name); node != "" {
		s.Keys = append(s.Keys, aiops.EntityKey("", "node", node))
	}
	if top := s.Top(); top != nil && !RecordsOwnerKind(top.Kind) {
		s.Unrecorded = top
	}
	return s, true
}

// podNode Pod 所在的节点；不知道为空串
func podNode(snap *cluster.ClusterSnapshot, namespace, name string) string {
	for i := range snap.Pods {
		if p := &snap.Pods[i].Summary; p.Namespace == namespace && p.Name == name {
			return p.NodeName
		}
	}
	return ""
}
