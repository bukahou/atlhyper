package baseline

import (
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
	return out
}

// startingPods 还在起的 Pod：它的 Deployment 可用副本够数、它建出来还没到发布的期限（cluster.Deployment.ProgressDeadline，
// 没写为 10 分钟）、还没就绪。有别的副本在接请求时，起得慢不是故障；过了期限还没就绪，K8s 也判这次发布没有进展。
// StatefulSet / DaemonSet 换 Pod 是先停再起，这期间可用的本来就不够数，不在其中。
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
	if len(grace) == 0 {
		return nil
	}
	deploymentOf := map[string]string{} // 「命名空间/ReplicaSet」→「命名空间/Deployment」
	for i := range snap.ReplicaSets {
		if rs := &snap.ReplicaSets[i]; rs.OwnerKind == "Deployment" {
			deploymentOf[rs.Namespace+"/"+rs.Name] = rs.Namespace + "/" + rs.OwnerName
		}
	}
	out := map[string]bool{}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.OwnerKind != "ReplicaSet" || p.Summary.CreatedAt.IsZero() || podIsReady(p) {
			continue
		}
		allowed, ok := grace[deploymentOf[p.Summary.Namespace+"/"+p.Summary.OwnerName]]
		if ok && at.Sub(p.Summary.CreatedAt) < allowed {
			out[p.Summary.Namespace+"/"+p.Summary.Name] = true
		}
	}
	return out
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
