package aiops

import (
	"time"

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
	var pods []*cluster.Pod
	basis = ActualRecoveryPodsReady
	if subjectType == "pod" {
		basis = ActualRecoveryPodReady
		for i := range snap.Pods {
			if p := &snap.Pods[i]; p.Summary.Namespace == ns && p.Summary.Name == name {
				pods = append(pods, p)
			}
		}
	} else if kind, found := workloadOwnerKinds[subjectType]; found {
		pods, _ = snap.PodsOwnedBy(ns, kind, name)
	}
	at, ok = lastReady(pods)
	if !ok {
		return time.Time{}, "", false
	}
	return at, basis, true
}

// ActualRecoveryOf 服务实际恢复：风险还没回落时为 nil；回落了时先用进入恢复观察时记下的时刻，没记下（改版前的事件、
// 记的时候还拿不到）或记下的不在这一轮异常期间时按现在的快照取；都拿不到时 At 为 nil，⛔ 不按别的时刻推
func ActualRecoveryOf(detail *IncidentDetail, snap *cluster.ClusterSnapshot, recorded *RecordedRecovery, now time.Time) *IncidentActualRecovery {
	var end time.Time
	switch {
	case detail.Clearing != nil:
		end = now
	case detail.State == StateRecovery || detail.State == StateStable:
		end = detail.StartedAt.Add(time.Duration(detail.DurationS) * time.Second)
	default:
		return nil
	}
	inRound := func(at time.Time) bool { return !at.Before(detail.RoundStartedAt) && !at.After(end) }
	if recorded != nil && inRound(recorded.At) {
		at := recorded.At
		return &IncidentActualRecovery{At: &at, Basis: recorded.Basis}
	}
	at, basis, ok := ObserveRecovery(detail.Subject, snap, time.Time{})
	if !ok || !inRound(at) {
		return &IncidentActualRecovery{}
	}
	return &IncidentActualRecovery{At: &at, Basis: basis}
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
