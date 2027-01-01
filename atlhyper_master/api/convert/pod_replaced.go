package convert

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 被节点赶走的 Pod 原因代码：缺的是哪样（页面按代码翻译）；认不出时就是 K8s 的 Evicted
const (
	reasonEvictedDisk   = "EvictedDisk"
	reasonEvictedMemory = "EvictedMemory"
	reasonEvictedPIDs   = "EvictedPIDs"
)

func evictedReason(p *cluster.Pod) string {
	switch p.Status.StarvedResource {
	case "ephemeral-storage", "inodes":
		return reasonEvictedDisk
	case "memory":
		return reasonEvictedMemory
	case "pids":
		return reasonEvictedPIDs
	}
	return cluster.PodReasonEvicted
}

// PodShownLevel Pod 的显示等级：替它的已经在跑时是「没有事」，其余与 PodStatusLevel 相同
func PodShownLevel(p *cluster.Pod, replaced cluster.ReplacedPods) model.StatusLevel {
	if replaced.Has(p) {
		return model.StatusInfo
	}
	return PodStatusLevel(p)
}

// PodShownRank 「不正常的在前」的档位：出错 0，有问题 1，其余 2，替它的已经在跑的 3
func PodShownRank(p *cluster.Pod, replaced cluster.ReplacedPods) int {
	if replaced.Has(p) {
		return 3
	}
	switch PodStatusLevel(p) {
	case model.StatusError:
		return 0
	case model.StatusWarning:
		return 1
	}
	return 2
}
