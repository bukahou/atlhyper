package aiops

import (
	"time"

	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// 主体类型 → 快照里 Pod 的所有者类型（经它找名下的 Pod）
var workloadOwnerKinds = map[string]string{"deployment": "Deployment", "statefulset": "StatefulSet", "daemonset": "DaemonSet"}

// RecordedRecovery 事件进入恢复观察那一刻记下的服务恢复时刻（主体的 Pod 都就绪、最后一个就绪的时刻；
// 探测开的事件为失败之后第一次打得开的那次探测）
type RecordedRecovery struct {
	At    time.Time
	Basis string // ActualRecoveryPodReady / ActualRecoveryPodsReady / ActualRecoveryProbeOK
}

// ObserveRecovery 看主体现在是否已恢复。探测开的事件（入口一类）给了失败之后第一次打得开的那次探测（probeOK）时按它；
// 否则按快照：主体是 Pod 时看它自己，是工作负载时看名下的 Pod（跑完的不算），都就绪时给最后一个变成就绪的时刻。
// 服务、入口这类没有就绪条件的主体（没给探测时刻），对象不在，有 Pod 没就绪或读不到时刻时 ok = false
func ObserveRecovery(subject string, snap *cluster.ClusterSnapshot, probeOK time.Time) (at time.Time, basis string, ok bool) {
	if !probeOK.IsZero() {
		return probeOK, ActualRecoveryProbeOK, true
	}
	if snap == nil {
		return time.Time{}, "", false
	}
	ns, subjectType, name := SplitEntityKey(subject)
	pods, basis := podsOf(subjectType, ns, name, snap)
	at, ok = lastReady(pods)
	if !ok {
		return time.Time{}, "", false
	}
	return at, basis, true
}

// ObjectSpan K8s 自己记的时刻：主体（工作负载、Pod、节点）里没就绪的，最早从什么时候起没就绪；都就绪了的，最后一个什么时候就绪的。
// 不是这几类、对象不在、时刻读不到时 ok 为假
func ObjectSpan(subject string, snap *cluster.ClusterSnapshot) (from, to time.Time, ok bool) {
	ns, subjectType, name := SplitEntityKey(subject)
	if subjectType == "node" {
		for i := range snap.Nodes {
			if n := &snap.Nodes[i]; n.Summary.Name == name {
				return nodeSpan(n)
			}
		}
		return from, to, false
	}
	pods, _ := podsOf(subjectType, ns, name, snap)
	for _, p := range pods {
		if p.IsFinished() {
			continue
		}
		if at, notReady := p.NotReadySince(); notReady && (from.IsZero() || at.Before(from)) {
			from = at
		}
	}
	if from.IsZero() {
		to, ok = lastReady(pods)
		return from, to, ok
	}
	return from, to, true
}

func nodeSpan(n *cluster.Node) (from, to time.Time, ok bool) {
	for _, c := range n.Conditions {
		if c.Type != "Ready" || c.LastTransitionTime.IsZero() {
			continue
		}
		if c.Status == "True" {
			return from, c.LastTransitionTime, true
		}
		return c.LastTransitionTime, to, true
	}
	return from, to, false
}

// podsOf 主体是 Pod 时它自己，是工作负载时名下的 Pod；basis 都就绪时恢复按哪一种说
func podsOf(subjectType, ns, name string, snap *cluster.ClusterSnapshot) (pods []*cluster.Pod, basis string) {
	if subjectType == "pod" {
		for i := range snap.Pods {
			if p := &snap.Pods[i]; p.Summary.Namespace == ns && p.Summary.Name == name {
				pods = append(pods, p)
			}
		}
		return pods, ActualRecoveryPodReady
	}
	if kind, found := workloadOwnerKinds[subjectType]; found {
		pods, _ = serviceresolve.Of(snap).PodsOwnedBy(ns, kind, name)
	}
	return pods, ActualRecoveryPodsReady
}

// ActualRecoveryOf 服务实际恢复：风险还没回落时为 nil；回落了时先用进入恢复观察时记下的时刻，没记下（改版前的事件、
// 记的时候还拿不到）或记下的不能用（见 recordedApplies）时按现在的快照取；都拿不到时 At 为 nil 并说明原因，⛔ 不按别的时刻推；
// 风险回落的时刻另给一项（RiskFellAt）。
// 失联关闭的（ClosedLost）一律未知：开始到关闭之间没有一直看着它，记下的、快照里的就绪时刻都说明不了它就此好了
func ActualRecoveryOf(detail *IncidentDetail, snap *cluster.ClusterSnapshot, recorded *RecordedRecovery, now time.Time) *IncidentActualRecovery {
	if detail.Recovery().Lost {
		return &IncidentActualRecovery{UnknownReason: RecoveryUnknownLost}
	}
	if detail.Recovery().NewUsual {
		return nil // 没有恢复，东西还是那个样子
	}
	var end, fell time.Time
	switch {
	case detail.Clearing != nil:
		end, fell = now, detail.Clearing.Since
	case detail.State == StateRecovery || detail.State == StateStable:
		end = detail.StartedAt.Add(time.Duration(detail.DurationS) * time.Second)
		fell = end
	default:
		return nil
	}
	inRound := func(at time.Time) bool { return !at.Before(detail.RoundStartedAt) && !at.After(end) }
	if recorded != nil && recordedApplies(detail, recorded, inRound, end) {
		at := recorded.At
		return &IncidentActualRecovery{At: &at, Basis: recorded.Basis, RiskFellAt: &fell}
	}
	at, basis, ok := ObserveRecovery(detail.Subject, snap, time.Time{})
	if !ok || !inRound(at) {
		reason := RecoveryUnknownNotObserved
		if !hasReadyState(detail.Subject) {
			reason = RecoveryUnknownNoReadyState
		}
		return &IncidentActualRecovery{UnknownReason: reason, RiskFellAt: &fell}
	}
	return &IncidentActualRecovery{At: &at, Basis: basis, RiskFellAt: &fell}
}

// hasReadyState 主体的对象有没有就绪状态可看：Pod 看自己，工作负载看名下的 Pod；服务、入口、日志这些没有
func hasReadyState(subject string) bool {
	_, subjectType, _ := SplitEntityKey(subject)
	return subjectType == "pod" || workloadOwnerKinds[subjectType] != ""
}

// recordedApplies 记下的服务恢复时刻能不能用：一般要落在这一轮异常期间。
// 探测恢复（失败之后第一次打得开的那次）是这一段回到线内时从读数里取的，而主控看到探测结果有延迟：
// 看到连续失败、开出事件时，后面那次打得开可能已经发生了，它就早于事件开始。所以探测恢复只要求不晚于这一轮的终点、
// 且晚于上一段异常的结束（上一段的值在复发时删掉；没删成时它不晚于上一段的结束，不会混进来）
func recordedApplies(detail *IncidentDetail, recorded *RecordedRecovery, inRound func(time.Time) bool, end time.Time) bool {
	if recorded.Basis != ActualRecoveryProbeOK {
		return inRound(recorded.At)
	}
	if recorded.At.After(end) {
		return false
	}
	if n := len(detail.Segments); n >= 2 {
		if prev := detail.Segments[n-2].EndedAt; prev != nil && !recorded.At.After(*prev) {
			return false
		}
	}
	return true
}

// lastReady 这些 Pod（跑完的不算）都就绪时，最后一个变成就绪的时刻；有没就绪的、读不到时刻的、或一个都没有时 ok = false
func lastReady(pods []*cluster.Pod) (time.Time, bool) {
	var last time.Time
	n := 0
	for _, p := range pods {
		if p.IsFinished() {
			continue
		}
		at, ok := p.ReadySince()
		if !ok {
			return time.Time{}, false
		}
		n++
		if at.After(last) {
			last = at
		}
	}
	return last, n > 0
}
