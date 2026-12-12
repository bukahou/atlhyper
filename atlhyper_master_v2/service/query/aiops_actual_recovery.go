package query

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// 主体类型 → 快照里 Pod 的所有者类型（经它找名下的 Pod）
var workloadOwnerKinds = map[string]string{"deployment": "Deployment", "statefulset": "StatefulSet", "daemonset": "DaemonSet"}

// actualRecoveryOf 服务实际恢复：风险还没回落时为 nil；回落了但快照里拿不到（服务、入口、日志这类没有就绪条件的主体，
// 对象不在，还有 Pod 没就绪，或就绪不在这一轮异常期间）时 At 为 nil，⛔ 不按别的时刻推
func actualRecoveryOf(detail *aiops.IncidentDetail, snap *cluster.ClusterSnapshot, now time.Time) *aiops.IncidentActualRecovery {
	var end time.Time
	switch {
	case detail.Clearing != nil:
		end = now
	case detail.State == aiops.StateRecovery || detail.State == aiops.StateStable:
		end = detail.StartedAt.Add(time.Duration(detail.DurationS) * time.Second)
	default:
		return nil
	}
	unknown := &aiops.IncidentActualRecovery{}
	if snap == nil {
		return unknown
	}
	ns, _, name := aiops.SplitEntityKey(detail.Subject)
	var pods []*cluster.Pod
	basis := aiops.ActualRecoveryPodsReady
	if detail.SubjectType == "pod" {
		basis = aiops.ActualRecoveryPodReady
		for i := range snap.Pods {
			if p := &snap.Pods[i]; p.Summary.Namespace == ns && p.Summary.Name == name {
				pods = append(pods, p)
			}
		}
	} else if kind, ok := workloadOwnerKinds[detail.SubjectType]; ok {
		pods, _ = snap.PodsOwnedBy(ns, kind, name)
	}
	at, ok := lastReady(pods)
	if !ok || at.Before(detail.RoundStartedAt) || at.After(end) {
		return unknown
	}
	return &aiops.IncidentActualRecovery{At: &at, Basis: basis}
}

// lastReady 这些 Pod（跑完的不算）都就绪时，最后一个变成就绪的时刻；有没就绪的、读不到时刻的、或一个都没有时 ok = false
func lastReady(pods []*cluster.Pod) (time.Time, bool) {
	var last time.Time
	n := 0
	for _, p := range pods {
		if p.IsFinished() {
			continue
		}
		at, ok := readySince(p)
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

// readySince Pod 就绪的话，就绪条件变成 True 的时刻
func readySince(p *cluster.Pod) (time.Time, bool) {
	for _, c := range p.Status.Conditions {
		if c.Type != "Ready" {
			continue
		}
		if c.Status != "True" {
			return time.Time{}, false
		}
		at, err := time.Parse(time.RFC3339, c.LastTransitionTime)
		return at, err == nil
	}
	return time.Time{}, false
}
