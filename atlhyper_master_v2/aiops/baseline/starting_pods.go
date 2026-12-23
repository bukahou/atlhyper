package baseline

import (
	"maps"
	"slices"
	"time"

	"AtlHyper/model_v3/cluster"
)

// unreadyExcused 「没就绪」「没在运行」不算异常的 Pod（键「命名空间/名字」）：滚动更新中正被换掉的，与还在起的
func unreadyExcused(snap *cluster.ClusterSnapshot, at time.Time) map[string]bool {
	out := replacedPods(snap)
	for key := range startingPods(snap, at) {
		out[key] = true
	}
	if snap != nil {
		if !snap.FetchedAt.IsZero() {
			at = snap.FetchedAt
		}
		maps.Copy(out, startingInPlace(snap, at))
	}
	return out
}

// startingPods 还在起的 Pod：它建出来还没到发布的期限（cluster.Deployment.ProgressDeadline，没写为 10 分钟）、还没就绪，
// 并且它的 Deployment 可用副本够数，或只差这几个刚建出来的（扩容：期望数先变大，新的还没起来，见 sameVersionShort）。
// 有别的副本在接请求时，起得慢不是故障；过了期限还没就绪，K8s 也判这次发布没有进展。
// StatefulSet / DaemonSet 换 Pod 是先停再起，这期间可用的本来就不够数，不在其中（见 startingInPlace）。
// 时刻用快照的采集时刻（与 Pod 的创建时刻同是集群一侧的钟），没有时用 at
func startingPods(snap *cluster.ClusterSnapshot, at time.Time) map[string]bool {
	if snap == nil {
		return nil
	}
	if !snap.FetchedAt.IsZero() {
		at = snap.FetchedAt
	}
	grace := map[string]time.Duration{} // 「命名空间/Deployment」→ 新 Pod 能起多久
	for i := range snap.Deployments {
		if d := &snap.Deployments[i]; enoughAvailable(d) {
			grace[d.Summary.Namespace+"/"+d.Summary.Name] = d.ProgressDeadline()
		}
	}
	added := map[string]int{} // 「命名空间/Deployment」→ 差几个
	for i := range snap.Deployments {
		if d := &snap.Deployments[i]; grace[d.Summary.Namespace+"/"+d.Summary.Name] == 0 && sameVersionShort(d) > 0 {
			added[d.Summary.Namespace+"/"+d.Summary.Name] = sameVersionShort(d)
			grace[d.Summary.Namespace+"/"+d.Summary.Name] = d.ProgressDeadline()
		}
	}
	if len(grace) == 0 {
		return nil
	}
	deploymentOf := map[string]string{} // 「命名空间/ReplicaSet」→「命名空间/Deployment」
	for i := range snap.ReplicaSets {
		if rs := &snap.ReplicaSets[i]; rs.OwnerKind == "Deployment" {
			deploymentOf[rs.Namespace+"/"+rs.Name] = rs.Namespace + "/" + rs.OwnerName
		}
	}
	out, coming := map[string]bool{}, map[string][]string{}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.OwnerKind != "ReplicaSet" || p.Summary.CreatedAt.IsZero() || podIsReady(p) {
			continue
		}
		deployment := deploymentOf[p.Summary.Namespace+"/"+p.Summary.OwnerName]
		allowed, ok := grace[deployment]
		if !ok || at.Sub(p.Summary.CreatedAt) >= allowed {
			continue
		}
		key := p.Summary.Namespace + "/" + p.Summary.Name
		if added[deployment] == 0 {
			out[key] = true
		} else if comingUp(p) {
			coming[deployment] = append(coming[deployment], key)
		}
	}
	for deployment, keys := range coming {
		if len(keys) >= added[deployment] { // 除了这几个还在起的，别的都好着
			for _, key := range keys {
				out[key] = true
			}
		}
	}
	return out
}

// sameVersionShort 没在换版本（副本都是现在这一版）、有副本在接请求的 Deployment 还差几个可用的；不是这样的为 0
func sameVersionShort(d *cluster.Deployment) int {
	want := d.Summary.Replicas
	if d.Summary.Available <= 0 || d.Summary.Updated < want || d.Status.Replicas > d.Summary.Updated {
		return 0
	}
	return int(want - d.Summary.Available)
}

// comingUp 正常地在起：排上了节点、没有卡在拉镜像或配置上、没有退出过
func comingUp(p *cluster.Pod) bool {
	if p.Summary.DeletionTimestamp != nil {
		return false
	}
	for _, c := range p.Status.Conditions {
		if c.Type == "PodScheduled" && c.Status == "False" {
			return false
		}
	}
	for i := range p.Containers {
		if c := &p.Containers[i]; c.RestartCount > 0 || c.State == "terminated" || c.State == "waiting" && c.StateReason != "" && c.StateReason != "ContainerCreating" && c.StateReason != "PodInitializing" {
			return false
		}
	}
	return true
}

// enoughAvailable 可用副本够数：K8s 写的 Available 条件（可用数 ≥ 期望数 − 滚动更新容许少的），快照里没带时要求一个不少。
// 一个可用的都没有时一律不算（策略可以写成允许全停）
func enoughAvailable(d *cluster.Deployment) bool {
	if d.Summary.Available <= 0 {
		return false
	}
	if i := slices.IndexFunc(d.Status.Conditions, func(c cluster.DeploymentCondition) bool { return c.Type == "Available" }); i >= 0 {
		return d.Status.Conditions[i].Status == "True"
	}
	return d.Summary.Available >= d.Summary.Replicas
}
