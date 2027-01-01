package baseline

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model/cluster"
)

// firstReadyWithin StatefulSet / DaemonSet 的新 Pod 起到就绪能用多久
const firstReadyWithin = cluster.DefaultProgressDeadline

// inPlaceWorkload 换 Pod 是先停再起的工作负载（StatefulSet、DaemonSet）的副本数
type inPlaceWorkload struct {
	kind, namespace, name string
	desired, ready        int32
	created               time.Time
	// changing 副本不够数是它自己正在做的事：滚动更新中，或刚建出来
	changing bool
}

// extractInPlaceImpact 与 extractDeploymentImpact 同一件事，看的是 StatefulSet 与 DaemonSet：不可用的到一半时，给它没就绪的 Pod
// 注入信号。正常在起的新 Pod 不算不可用：有别的副本在接请求，或工作负载正在滚动更新、刚建出来
func extractInPlaceImpact(snap *cluster.ClusterSnapshot, now int64) []*aiops.AnomalyResult {
	at := time.Unix(now, 0)
	if !snap.FetchedAt.IsZero() {
		at = snap.FetchedAt
	}
	workloads := inPlaceWorkloads(snap, at)
	if len(workloads) == 0 {
		return nil
	}
	replaced := replacedPods(snap)
	// unready 这个 Pod 没就绪、又不是正被换掉的；starting 是其中正常在起的
	look := func(pod *cluster.Pod) (owner string, w inPlaceWorkload, unready, starting bool) {
		owner = aiops.EntityKey(pod.Summary.Namespace, pod.Summary.OwnerKind, pod.Summary.OwnerName)
		w, ok := workloads[owner]
		if !ok || !isPodUnhealthy(pod) || replaced[pod.Summary.Namespace+"/"+pod.Summary.Name] {
			return owner, w, false, false
		}
		return owner, w, true, w.firstBuild(pod) || (w.ready > 0 || w.changing) && at.Sub(pod.Summary.CreatedAt) < firstReadyWithin && comingUp(pod)
	}
	coming := map[string]int32{}
	for i := range snap.Pods {
		if owner, _, _, starting := look(&snap.Pods[i]); starting {
			coming[owner]++
		}
	}
	var results []*aiops.AnomalyResult
	for i := range snap.Pods {
		owner, w, unready, starting := look(&snap.Pods[i])
		if !unready || starting {
			continue
		}
		ratio := float64(max(w.desired-w.ready-coming[owner], 0)) / float64(w.desired)
		if r := impactOf(&snap.Pods[i], w.kind, w.namespace, w.name, ratio, now); r != nil {
			results = append(results, r)
		}
	}
	return results
}

// inPlaceWorkloads 期望副本大于 0 的 StatefulSet 与 DaemonSet，键与 Pod 的上级对得上
func inPlaceWorkloads(snap *cluster.ClusterSnapshot, at time.Time) map[string]inPlaceWorkload {
	out := make(map[string]inPlaceWorkload, len(snap.StatefulSets)+len(snap.DaemonSets))
	add := func(w inPlaceWorkload) {
		if w.desired > 0 {
			w.changing = w.changing || at.Sub(w.created) < firstReadyWithin
			out[aiops.EntityKey(w.namespace, w.kind, w.name)] = w
		}
	}
	for i := range snap.StatefulSets {
		s := &snap.StatefulSets[i]
		add(inPlaceWorkload{kind: "StatefulSet", namespace: s.Summary.Namespace, name: s.Summary.Name,
			desired: s.Summary.Replicas, ready: s.Summary.Ready, created: s.Summary.CreatedAt, changing: s.RollingTo() != ""})
	}
	for i := range snap.DaemonSets {
		d := &snap.DaemonSets[i].Summary
		add(inPlaceWorkload{kind: "DaemonSet", namespace: d.Namespace, name: d.Name,
			desired: d.DesiredNumberScheduled, ready: d.NumberReady, created: d.CreatedAt, changing: d.UpdatedNumberScheduled < d.DesiredNumberScheduled})
	}
	return out
}

// firstBuild 跟着工作负载一起建出来、容器一次都没起来过的（等卷、排不上节点、拉镜像）：它还没接过请求，谈不上不可用；没就绪那一条照报
func (w inPlaceWorkload) firstBuild(pod *cluster.Pod) bool {
	if w.ready > 0 || pod.Summary.CreatedAt.Sub(w.created) >= firstReadyWithin {
		return false
	}
	for i := range pod.Containers {
		if c := &pod.Containers[i]; c.State == "running" || c.State == "terminated" || c.RestartCount > 0 {
			return false
		}
	}
	return true
}

// impactOf 工作负载不可用的比例落在它一个没就绪的 Pod 上；不到一半时为 nil
func impactOf(pod *cluster.Pod, kind, namespace, name string, ratio float64, now int64) *aiops.AnomalyResult {
	score := deploymentImpactScore(ratio)
	if score == 0 {
		return nil
	}
	return &aiops.AnomalyResult{
		EntityKey:    aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name),
		MetricName:   "deployment_impact",
		CurrentValue: ratio,
		Baseline:     0,
		Deviation:    ratio * 10,
		Score:        score,
		IsAnomaly:    true,
		DetectedAt:   now,
		Reason:       unavailablePercent(ratio),
		Detail:       unavailableText(kind, namespace, name, ratio),
	}
}
