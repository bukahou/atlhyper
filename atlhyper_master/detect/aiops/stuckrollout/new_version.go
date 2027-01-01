package stuckrollout

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// OldVersionServing 正在换版本的 Deployment：能接请求的够数，坏的都不在接请求的那一版里。broken 为真 = 没起来的那几版说得出是起不来
// （反复退出、拉不到镜像、建不出容器，不是还在启动）。不等发布期限（那是 Find）。
// StatefulSet、DaemonSet 先停旧的再起新的，副本一定不够，不算
func OldVersionServing(subjectKey string, snap *cluster.ClusterSnapshot) (serving, broken bool) {
	namespace, kind, name := aiops.SplitEntityKey(subjectKey)
	if kind != "deployment" || snap == nil {
		return false, false
	}
	var d *cluster.Deployment
	for i := range snap.Deployments {
		if one := &snap.Deployments[i]; one.Summary.Namespace == namespace && one.Summary.Name == name {
			d = one
			break
		}
	}
	if d == nil || d.Summary.Replicas <= 0 || d.Summary.Available < d.Summary.Replicas || d.Status.Replicas <= d.Summary.Updated || !cluster.GenerationObserved(d.Summary.Generation, d.Status.ObservedGeneration) {
		return false, false
	}
	up := map[string]bool{} // 有副本在接请求的那几版
	owned, versions := serviceresolve.Of(snap).PodsOwnedBy(namespace, "Deployment", name)
	for i := range snap.ReplicaSets {
		if rs := &snap.ReplicaSets[i]; rs.Namespace == namespace && slices.Contains(versions, rs.Name) && rs.AvailableReplicas > 0 {
			up[rs.Name] = true
		}
	}
	var down []*cluster.Pod
	for _, p := range owned {
		switch {
		case p.Summary.DeletionTimestamp != nil || p.IsReady():
		case up[p.Summary.OwnerName]:
			return false, false
		default:
			down = append(down, p)
		}
	}
	reason, _ := whyNotUp(down)
	return true, reason == aiops.RolloutCrashing || reason == aiops.RolloutImagePull || reason == aiops.RolloutCannotStart
}
