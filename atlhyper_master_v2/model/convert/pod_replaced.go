package convert

import (
	"time"

	"AtlHyper/atlhyper_master_v2/model"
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

// ReplacedPods 被节点赶走、替它的已经在跑的 Pod（命名空间/名字）。K8s 会把对象一直留着，但现在没有事：
// 清单里不算不正常、排在最后。还没有谁替它的照旧算出错
type ReplacedPods map[string]bool

// replacementSlack 控制器看到 Pod 没了才建新的，两边的时刻来自不同的机器：允许差这么多
const replacementSlack = time.Minute

// FindReplacedPods 快照里哪些被赶走的 Pod 已经有替它的了：同一个工作负载（ReplicaSet 换成它所属的 Deployment）在它没了之后建出来的 Pod 就绪或跑完了。
// 以前就在的别的副本不算替它的
func FindReplacedPods(snap *cluster.ClusterSnapshot) ReplacedPods {
	var gone []*cluster.Pod
	for i := range snap.Pods {
		if snap.Pods[i].IsEvicted() && snap.Pods[i].Summary.OwnerName != "" {
			gone = append(gone, &snap.Pods[i])
		}
	}
	if len(gone) == 0 {
		return nil
	}
	deployments := make(map[string]string, len(snap.ReplicaSets))
	for i := range snap.ReplicaSets {
		if r := &snap.ReplicaSets[i]; r.OwnerKind == "Deployment" {
			deployments[r.Namespace+"/"+r.Name] = r.OwnerName
		}
	}
	workload := func(p *cluster.Pod) string {
		s := &p.Summary
		if s.OwnerKind == "ReplicaSet" && deployments[s.Namespace+"/"+s.OwnerName] != "" {
			return "Deployment/" + s.Namespace + "/" + deployments[s.Namespace+"/"+s.OwnerName]
		}
		return s.OwnerKind + "/" + s.Namespace + "/" + s.OwnerName
	}
	newest := map[string]time.Time{}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.IsSucceeded() || (p.IsRunning() && p.IsReady()) {
			if k := workload(p); p.Summary.CreatedAt.After(newest[k]) {
				newest[k] = p.Summary.CreatedAt
			}
		}
	}
	out := ReplacedPods{}
	for _, p := range gone {
		since, ok := p.NotReadySince()
		if !ok {
			since = p.Summary.CreatedAt.Add(2 * replacementSlack) // 读不到它什么时候没的：至少要比它晚建出来
		}
		if at, any := newest[workload(p)]; any && !at.Before(since.Add(-replacementSlack)) {
			out[p.Summary.Namespace+"/"+p.Summary.Name] = true
		}
	}
	return out
}

// Has 这个 Pod 是不是被赶走、替它的已经在跑
func (r ReplacedPods) Has(p *cluster.Pod) bool { return r[p.Summary.Namespace+"/"+p.Summary.Name] }

// Level Pod 的显示等级：替它的已经在跑时是「没有事」，其余与 PodStatusLevel 相同
func (r ReplacedPods) Level(p *cluster.Pod) model.StatusLevel {
	if r.Has(p) {
		return model.StatusInfo
	}
	return PodStatusLevel(p)
}

// Rank 「不正常的在前」的档位：出错 0，有问题 1，其余 2，替它的已经在跑的 3
func (r ReplacedPods) Rank(p *cluster.Pod) int {
	if r.Has(p) {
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
