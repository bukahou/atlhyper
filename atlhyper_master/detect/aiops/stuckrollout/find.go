// Package stuckrollout 「发布卡住」：一次发布过了期限还没完成。旧副本多半还在接请求，别的检测只看得到「有个 Pod 没就绪」，
// 分不出是发布没成；发布的人不盯着页面就不知道。
//
// Deployment 先看 K8s 自己的判断（Progressing 条件写着 ProgressDeadlineExceeded）；没有、或期限写成不设的，按最近一次有进展的时刻算。
// StatefulSet、DaemonSet 没有这个条件：正在换版本、有 Pod 一直没就绪，而且这么久没有别的 Pod 起来。
// 暂停的、缩到 0 的、控制器还没看到这次改动的不算
package stuckrollout

import (
	"cmp"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

const (
	conditionProgressing   = "Progressing"
	conditionReplicaFail   = "ReplicaFailure"
	reasonNewRSAvailable   = "NewReplicaSetAvailable"
	reasonDeadlineExceeded = "ProgressDeadlineExceeded"
	updateOnDelete         = "OnDelete"
)

// Find 这份快照里卡住的发布，按对象排好。时刻用快照的采集时刻（与 K8s 写的时刻同是集群一侧的钟），没有时用 at
func Find(snap *cluster.ClusterSnapshot, at time.Time) []aiops.StuckRollout {
	if snap == nil {
		return nil
	}
	if !snap.FetchedAt.IsZero() {
		at = snap.FetchedAt
	}
	f := finder{snap: snap, at: at, pods: serviceresolve.Of(snap)}
	newest := snap.NewestReplicaSets()
	for i := range snap.Deployments {
		d := &snap.Deployments[i]
		f.deployment(d, newest[d.Summary.Namespace+"/"+d.Summary.Name])
	}
	for i := range snap.StatefulSets {
		s := &snap.StatefulSets[i]
		if s.RollingTo() != "" && cluster.GenerationObserved(s.Summary.Generation, s.Status.ObservedGeneration) {
			f.oneByOne("StatefulSet", s.Summary.Namespace, s.Summary.Name, int(s.Summary.Replicas), int(s.Summary.Available))
		}
	}
	for i := range snap.DaemonSets {
		d := &snap.DaemonSets[i]
		waits := d.Spec.UpdateStrategy != nil && d.Spec.UpdateStrategy.Type == updateOnDelete
		if !waits && d.Status.UpdatedNumberScheduled < d.Status.DesiredNumberScheduled && cluster.GenerationObserved(d.Summary.Generation, d.Status.ObservedGeneration) {
			f.oneByOne("DaemonSet", d.Summary.Namespace, d.Summary.Name, int(d.Status.DesiredNumberScheduled), int(d.Status.NumberAvailable))
		}
	}
	slices.SortFunc(f.found, func(a, b aiops.StuckRollout) int { return cmp.Compare(a.SubjectKey, b.SubjectKey) })
	return f.found
}

type finder struct {
	snap  *cluster.ClusterSnapshot
	at    time.Time
	pods  serviceresolve.Resolver
	found []aiops.StuckRollout
}

func (f *finder) deployment(d *cluster.Deployment, newest *cluster.ReplicaSet) {
	want := d.Summary.Replicas
	if d.Spec.Replicas != nil {
		want = *d.Spec.Replicas
	}
	if d.Summary.Paused || want == 0 || newest == nil || !cluster.GenerationObserved(d.Summary.Generation, d.Status.ObservedGeneration) {
		return
	}
	owned, _ := f.pods.PodsOwnedBy(d.Summary.Namespace, "Deployment", d.Summary.Name)
	fresh := slices.DeleteFunc(slices.Clone(owned), func(p *cluster.Pod) bool { return p.Summary.OwnerName != newest.Name })
	since, stuck := time.Time{}, false
	progressing := slices.IndexFunc(d.Status.Conditions, func(c cluster.DeploymentCondition) bool { return c.Type == conditionProgressing })
	switch {
	case progressing >= 0:
		c := d.Status.Conditions[progressing]
		switch {
		case c.Status == "False" && c.Reason == reasonDeadlineExceeded:
			since, stuck = c.LastUpdateTime.Add(-d.ProgressDeadline()), true
		case c.Status == "True" && c.Reason != reasonNewRSAvailable:
			since = c.LastUpdateTime
		}
	case d.Status.Replicas > d.Summary.Updated: // 没有条件：旧版本的还在，才认得出是在发布（副本少了也可能是节点断了、被赶走）
		since = lastProgress(fresh)
	}
	if since.IsZero() || !stuck && f.at.Sub(since) < d.ProgressDeadline() {
		return
	}
	reason, container := whyNotUp(fresh)
	if len(fresh) == 0 && slices.ContainsFunc(d.Status.Conditions, func(c cluster.DeploymentCondition) bool { return c.Type == conditionReplicaFail && c.Status == "True" }) {
		reason = aiops.RolloutNoPods
	}
	f.add("deployment", d.Summary.Namespace, d.Summary.Name, aiops.StuckRollout{Since: since, Reason: reason, Container: container,
		OldServing: d.Summary.Available > newest.AvailableReplicas, Available: int(d.Summary.Available), Desired: int(want), Held: !f.snap.WorkloadsCollected("Deployment")})
}

// oneByOne 一个一个换的：正在换版本，有 Pod 没就绪，从最近一个 Pod 建出来或就绪起过了期限
func (f *finder) oneByOne(kind, namespace, name string, want, available int) {
	owned, _ := f.pods.PodsOwnedBy(namespace, kind, name)
	since := lastProgress(owned)
	waiting := slices.DeleteFunc(slices.Clone(owned), func(p *cluster.Pod) bool { return p.IsReady() || p.Summary.DeletionTimestamp != nil })
	if want == 0 || len(waiting) == 0 || since.IsZero() || f.at.Sub(since) < cluster.DefaultProgressDeadline {
		return
	}
	reason, container := whyNotUp(waiting)
	key := map[string]string{"StatefulSet": "statefulset", "DaemonSet": "daemonset"}[kind]
	f.add(key, namespace, name, aiops.StuckRollout{Since: since, Reason: reason, Container: container, OldServing: available > 0, Available: available, Desired: want,
		Held: !f.snap.WorkloadsCollected(kind)})
}

func (f *finder) add(kind, namespace, name string, s aiops.StuckRollout) {
	s.SubjectKey = aiops.EntityKey(namespace, kind, name)
	f.found = append(f.found, s)
}

// lastProgress 这些 Pod 里最近一个建出来、或变成就绪的时刻；一个 Pod 都没有时为零
func lastProgress(pods []*cluster.Pod) time.Time {
	var last time.Time
	for _, p := range pods {
		if p.Summary.CreatedAt.After(last) {
			last = p.Summary.CreatedAt
		}
		if ready, ok := p.ReadySince(); ok && ready.After(last) {
			last = ready
		}
	}
	return last
}

// whyNotUp 这些 Pod 停在哪一步：几个都没起来时取说得最明白的
func whyNotUp(pods []*cluster.Pod) (reason, container string) {
	order := []string{aiops.RolloutImagePull, aiops.RolloutCannotStart, aiops.RolloutCrashing, aiops.RolloutUnschedulable, aiops.RolloutNotReady, aiops.RolloutStarting}
	reason = aiops.RolloutStarting
	for _, p := range pods {
		if p.IsReady() {
			continue
		}
		r, c := podStep(p)
		if slices.Index(order, r) < slices.Index(order, reason) || container == "" && r == reason {
			reason, container = r, c
		}
	}
	return reason, container
}

func podStep(p *cluster.Pod) (reason, container string) {
	for _, c := range p.Status.Conditions {
		if c.Type == "PodScheduled" && c.Status == "False" {
			return aiops.RolloutUnschedulable, ""
		}
	}
	for _, list := range [][]cluster.PodContainerDetail{p.InitContainers, p.Containers} {
		for i := range list {
			c := &list[i]
			switch {
			case c.State == "waiting":
				switch c.StateReason {
				case "ImagePullBackOff", "ErrImagePull", "InvalidImageName":
					return aiops.RolloutImagePull, c.Name
				case "CrashLoopBackOff":
					return aiops.RolloutCrashing, c.Name
				case "CreateContainerConfigError", "CreateContainerError", "RunContainerError", "StartError":
					return aiops.RolloutCannotStart, c.Name
				}
			case !c.Ready && c.RestartCount > 0:
				return aiops.RolloutCrashing, c.Name
			}
		}
	}
	for i := range p.Containers {
		if c := &p.Containers[i]; c.State == "running" && !c.Ready {
			return aiops.RolloutNotReady, c.Name
		}
	}
	return aiops.RolloutStarting, ""
}
