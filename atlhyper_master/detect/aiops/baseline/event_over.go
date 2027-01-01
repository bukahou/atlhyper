package baseline

import (
	"slices"

	"AtlHyper/model_v3/cluster"
)

// podEventOver 这条 critical 事件说的那件事过去了没有。K8s 的事件只记发生过，不记什么时候好的，好没好看 Pod 现在的样子：
//   - 就绪了、跑完了：都过去了（崩过一次又起来的由容器状态判，见 RecentCrashWindow）
//   - 没排上节点：排上了就过去了，之后起得慢是另一回事（由「没就绪」判）
//   - 卷挂不上：容器起来过（init 容器也算）就过去了
func podEventOver(pod *cluster.Pod, reason string) bool {
	if pod.IsSucceeded() || podIsReady(pod) {
		return true
	}
	switch reason {
	case "FailedScheduling":
		return pod.Summary.NodeName != ""
	case "FailedMount", "FailedAttachVolume":
		started := func(c cluster.PodContainerDetail) bool { return c.State == "running" || c.State == "terminated" }
		return slices.ContainsFunc(pod.Containers, started) || slices.ContainsFunc(pod.InitContainers, started)
	}
	return false
}

// podIsReady 按就绪条件判；快照里没带这一条时看容器是不是都就绪（一个容器都没列出的不算）
func podIsReady(pod *cluster.Pod) bool {
	if slices.ContainsFunc(pod.Status.Conditions, func(c cluster.PodCondition) bool { return c.Type == "Ready" }) {
		return pod.IsReady()
	}
	return len(pod.Containers) > 0 && !isPodUnhealthy(pod)
}
