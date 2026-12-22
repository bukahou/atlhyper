package expected

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

const (
	// settleAfterRollout 发布完成后多久之内出的问题还算这次发布带的；满这么久还断着就转成正常故障
	settleAfterRollout = 2 * time.Minute
	// defaultProgressDeadline 发布的期限没写时 K8s 的默认值；StatefulSet / DaemonSet 没有这一项，用同一个
	defaultProgressDeadline = 10 * time.Minute
	// defaultTerminationGrace 停止宽限期没写时 K8s 的默认值
	defaultTerminationGrace = 30 * time.Second
	// recordLag 变更记录的时刻比模板真正变化晚多少：一个快照间隔，加上重启后第一份快照到的时间
	recordLag = 30 * time.Second
	// recordLookback 往前多久找这次发布的变更记录
	recordLookback = 15 * time.Minute

	strategyRecreate       = "Recreate"
	conditionProgressing   = "Progressing"
	conditionReplicaFail   = "ReplicaFailure"
	reasonNewRSAvailable   = "NewReplicaSetAvailable"
	reasonDeadlineExceeded = "ProgressDeadlineExceeded"
)

// rolloutWindow 一个工作负载最近一次「停旧起新」的发布的起止，全部取自 K8s 自己的状态
type rolloutWindow struct {
	start     time.Time // 旧的最早什么时候开始停
	completed time.Time // 新的什么时候全部可用；零 = 还在进行
	deadline  time.Time // 到这一刻还没完成就算超期
	failed    bool
}

// covers 这一刻出的问题是不是这次发布带的
func (w *rolloutWindow) covers(brokeAt time.Time) bool {
	return !brokeAt.Before(w.start) && (w.completed.IsZero() || !brokeAt.After(w.completed.Add(settleAfterRollout)))
}

// until 到哪一刻还断着就转成正常故障：完成了的 = 完成后 2 分钟，还在进行的 = 发布的期限
func (w *rolloutWindow) until() time.Time {
	if !w.completed.IsZero() {
		return w.completed.Add(settleAfterRollout)
	}
	return w.deadline
}

// recordedRollout 变更记录里这个工作负载最近一次发布的时刻；没有时 ok = false
type recordedRollout func(kind string) (at time.Time, ok bool, err error)

// windowOf 工作负载最近一次发布的起止；发布的策略不会断、没有发布、定不准时为 nil；
// 正在发布但还看不出从什么时候开始停时返回 ErrInterruptionNotReady
func windowOf(snap *cluster.ClusterSnapshot, ref serviceresolve.WorkloadRef, recorded recordedRollout) (*rolloutWindow, error) {
	switch ref.Kind {
	case "Deployment":
		for i := range snap.Deployments {
			if d := &snap.Deployments[i]; d.Summary.Namespace == ref.Namespace && d.Summary.Name == ref.Name {
				return deploymentWindow(snap, d, recorded)
			}
		}
	case "StatefulSet":
		for i := range snap.StatefulSets {
			if s := &snap.StatefulSets[i]; s.Summary.Namespace == ref.Namespace && s.Summary.Name == ref.Name {
				if !replacesSoleReplica(replicasOf(s.Spec.Replicas), s.Spec.UpdateStrategy) {
					return nil, nil
				}
				rolling := s.RollingTo() != "" || !cluster.GenerationObserved(s.Summary.Generation, s.Status.ObservedGeneration)
				return soleReplicaWindow(snap, ref, rolling, recorded)
			}
		}
	case "DaemonSet":
		for i := range snap.DaemonSets {
			if d := &snap.DaemonSets[i]; d.Summary.Namespace == ref.Namespace && d.Summary.Name == ref.Name {
				if !replacesSoleReplica(d.Status.DesiredNumberScheduled, d.Spec.UpdateStrategy) {
					return nil, nil
				}
				rolling := d.Status.UpdatedNumberScheduled < d.Status.DesiredNumberScheduled || !cluster.GenerationObserved(d.Summary.Generation, d.Status.ObservedGeneration)
				return soleReplicaWindow(snap, ref, rolling, recorded)
			}
		}
	}
	return nil, nil
}

// deploymentWindow 策略是 Recreate 的 Deployment：控制器先把旧 ReplicaSet 缩到 0、等旧 Pod 全停，之后才建新的。
// 暂停的、期望 0 个副本的不会自己停旧起新，不算
func deploymentWindow(snap *cluster.ClusterSnapshot, d *cluster.Deployment, recorded recordedRollout) (*rolloutWindow, error) {
	if d.Spec.Strategy == nil || d.Spec.Strategy.Type != strategyRecreate || d.Summary.Paused || replicasOf(d.Spec.Replicas) == 0 {
		return nil, nil
	}
	newest := snap.NewestReplicaSets()[d.Summary.Namespace+"/"+d.Summary.Name]
	if newest == nil {
		return nil, nil // 旧版 Agent 不报版本号：认不出哪个是新的
	}
	if !cluster.GenerationObserved(d.Summary.Generation, d.Status.ObservedGeneration) {
		return nil, aiops.ErrInterruptionNotReady // 控制器还没看到这次改动：旧的还没开始停
	}
	deadline := defaultProgressDeadline
	if s := d.Spec.ProgressDeadlineSeconds; s != nil && *s > 0 {
		deadline = time.Duration(*s) * time.Second
	}
	owned, _ := serviceresolve.Of(snap).PodsOwnedBy(d.Summary.Namespace, "Deployment", d.Summary.Name)
	if allScaledDown(snap, d) {
		// 旧的正在停、新的还没建：这时 Progressing 写的还是上一次发布，只能看正在删除的旧 Pod
		start, ok := earliestDeletion(owned)
		if !ok {
			return nil, aiops.ErrInterruptionNotReady
		}
		return &rolloutWindow{start: start, deadline: start.Add(deadline)}, nil
	}

	current := podsOf(owned, newest.Name)
	w := &rolloutWindow{start: newest.CreatedAt.Add(-terminationGrace(current))}
	since := newest.CreatedAt // 比它早的条件说的是上一次发布
	if reusedReplicaSet(snap, d, newest) {
		at, ok, err := recorded("deployment")
		if err != nil || !ok {
			return nil, err // 回滚复用旧的 ReplicaSet，它的创建时刻不是这一次的；变更记录里也没有时定不准
		}
		w.start = at.Add(-recordLag)
		since = w.start
	}
	w.deadline = w.start.Add(deadline)
	for _, c := range d.Status.Conditions {
		if c.LastUpdateTime.Before(since) {
			continue
		}
		switch {
		case c.Type == conditionProgressing && c.Reason == reasonNewRSAvailable:
			w.completed = c.LastUpdateTime
		case c.Type == conditionProgressing && c.Reason == reasonDeadlineExceeded, c.Type == conditionReplicaFail && c.Status == "True":
			w.failed = true
		}
	}
	if w.completed.IsZero() && newest.AvailableReplicas >= replicasOf(d.Spec.Replicas) {
		// 回滚时控制器可能不更新条件：新的都可用了，取最后一个就绪的时刻
		w.completed = lastReady(current)
	}
	return w, nil
}

// soleReplicaWindow 只有一个副本在服务的 StatefulSet / DaemonSet：换 Pod 时先删旧的再建新的。
// 它们的状态里没有时刻，起止从 Pod 上取；换 Pod 也可能是被驱逐、被人删，所以还要有发布的依据：状态写着正在换版本，或变更记录里有这一次
func soleReplicaWindow(snap *cluster.ClusterSnapshot, ref serviceresolve.WorkloadRef, rolling bool, recorded recordedRollout) (*rolloutWindow, error) {
	pods, _ := serviceresolve.Of(snap).PodsOwnedBy(ref.Namespace, ref.Kind, ref.Name)
	if !rolling {
		at, ok, err := recorded(strings.ToLower(ref.Kind))
		if err != nil || !ok {
			return nil, err
		}
		if len(pods) != 1 || pods[0].Summary.CreatedAt.Before(at.Add(-recordLag)) {
			return nil, nil // 记下的那次发布之后没有换过 Pod
		}
	}
	if start, ok := earliestDeletion(pods); ok {
		return &rolloutWindow{start: start, deadline: start.Add(defaultProgressDeadline)}, nil
	}
	if len(pods) != 1 {
		return nil, aiops.ErrInterruptionNotReady
	}
	start := pods[0].Summary.CreatedAt.Add(-terminationGrace(pods))
	return &rolloutWindow{start: start, completed: lastReady(pods), deadline: start.Add(defaultProgressDeadline)}, nil
}

// replacesSoleReplica 只有一个副本、控制器自己换 Pod、换的时候不先多起一个：换版本时一定会断
func replacesSoleReplica(replicas int32, strategy *cluster.UpdateStrategy) bool {
	if replicas != 1 {
		return false
	}
	if strategy == nil {
		return true
	}
	surge := strategy.MaxSurge == "" || strategy.MaxSurge == "0" || strategy.MaxSurge == "0%"
	return (strategy.Type == "" || strategy.Type == "RollingUpdate") && surge
}

func replicasOf(n *int32) int32 {
	if n == nil {
		return 1 // K8s 的默认值
	}
	return *n
}

// allScaledDown 名下的 ReplicaSet 全都缩到 0
func allScaledDown(snap *cluster.ClusterSnapshot, d *cluster.Deployment) bool {
	for i := range snap.ReplicaSets {
		if rs := &snap.ReplicaSets[i]; ownedBy(rs, d) && rs.Replicas > 0 {
			return false
		}
	}
	return true
}

// reusedReplicaSet 现在这一版用的是以前建的 ReplicaSet（回滚）：名下还有比它建得晚的
func reusedReplicaSet(snap *cluster.ClusterSnapshot, d *cluster.Deployment, newest *cluster.ReplicaSet) bool {
	for i := range snap.ReplicaSets {
		if rs := &snap.ReplicaSets[i]; ownedBy(rs, d) && rs.CreatedAt.After(newest.CreatedAt) {
			return true
		}
	}
	return false
}

func ownedBy(rs *cluster.ReplicaSet, d *cluster.Deployment) bool {
	return rs.Namespace == d.Summary.Namespace && rs.OwnerKind == "Deployment" && rs.OwnerName == d.Summary.Name
}

func podsOf(pods []*cluster.Pod, owner string) []*cluster.Pod {
	var out []*cluster.Pod
	for _, p := range pods {
		if p.Summary.OwnerName == owner {
			out = append(out, p)
		}
	}
	return out
}

// earliestDeletion 正在删除的 Pod 里最早发起删除的时刻
func earliestDeletion(pods []*cluster.Pod) (time.Time, bool) {
	var first time.Time
	for _, p := range pods {
		if d, ok := p.Deletion(); ok && (first.IsZero() || d.RequestedAt.Before(first)) {
			first = d.RequestedAt
		}
	}
	return first, !first.IsZero()
}

// lastReady 这些 Pod 里最后一个就绪的时刻；有一个没就绪（或一个都没有）时为零
func lastReady(pods []*cluster.Pod) time.Time {
	var last time.Time
	for _, p := range pods {
		at, ok := p.ReadySince()
		if !ok {
			return time.Time{}
		}
		if at.After(last) {
			last = at
		}
	}
	return last
}

// terminationGrace 停止宽限期（新旧两版一般相同，旧的多半已经不在，取新的）；取最长的那个，没有 Pod 或没写时用默认值
func terminationGrace(pods []*cluster.Pod) time.Duration {
	grace := defaultTerminationGrace
	for _, p := range pods {
		if s := p.Spec.TerminationGracePeriodSeconds; s != nil && time.Duration(*s)*time.Second > grace {
			grace = time.Duration(*s) * time.Second
		}
	}
	return grace
}
