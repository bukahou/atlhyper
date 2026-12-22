package aiops

import (
	"testing"
	"time"

	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func readyPod(ns, name, ownerKind, owner string, ready bool, at time.Time) cluster.Pod {
	status := "False"
	if ready {
		status = "True"
	}
	return cluster.Pod{Summary: cluster.PodSummary{Namespace: ns, Name: name, OwnerKind: ownerKind, OwnerName: owner},
		Status: cluster.PodStatus{Conditions: []cluster.PodCondition{{Type: "Ready", Status: status, LastTransitionTime: at.UTC().Format(time.RFC3339)}}}}
}

// 服务实际恢复：工作负载名下的 Pod 都就绪、最后一个就绪落在这一轮异常里才写；拿不到写未知；还没回落的不给
func TestActualRecoveryOf(t *testing.T) {
	start := time.Date(2026, 1, 1, 11, 2, 0, 0, time.UTC)
	ready := start.Add(15 * time.Minute)
	now := start.Add(40 * time.Minute)
	snapWith := func(pods ...cluster.Pod) *cluster.ClusterSnapshot {
		return &cluster.ClusterSnapshot{
			ReplicaSets: []cluster.ReplicaSet{{CommonMeta: modelv3.CommonMeta{Name: "web-7f", Namespace: "shop", OwnerKind: "Deployment", OwnerName: "web"}}},
			Pods:        pods,
		}
	}
	detail := func(subject string, state EntityState, durationS int64) *IncidentDetail {
		d := &IncidentDetail{}
		d.Subject, d.State, d.StartedAt, d.DurationS = subject, state, start, durationS
		_, d.SubjectType, _ = SplitEntityKey(subject)
		d.RoundStartedAt = start
		return d
	}
	recovered := detail("shop/deployment/web", StateRecovery, 23*60)

	got := ActualRecoveryOf(recovered, snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, ready)), nil, now)
	if got == nil || got.At == nil || !got.At.Equal(ready) || got.Basis != ActualRecoveryPodsReady {
		t.Fatalf("Deployment 的 Pod 就绪：%+v", got)
	}

	cases := map[string]*cluster.ClusterSnapshot{
		"有 Pod 没就绪": snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, ready), readyPod("shop", "web-7f-b", "ReplicaSet", "web-7f", false, ready)),
		"就绪在开始之前":   snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, start.Add(-time.Hour))),
		"就绪在异常结束之后": snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, start.Add(30*time.Minute))),
		"没有 Pod":    snapWith(),
		"没有快照":      nil,
	}
	for name, snap := range cases {
		if got := ActualRecoveryOf(recovered, snap, nil, now); got == nil || got.At != nil || got.Basis != "" {
			t.Errorf("%s：应写未知，实际 %+v", name, got)
		}
	}

	pod := detail("shop/pod/web-7f-a", StateStable, 23*60)
	if got := ActualRecoveryOf(pod, snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, ready)), nil, now); got == nil || got.At == nil || got.Basis != ActualRecoveryPodReady {
		t.Errorf("Pod 主体：%+v", got)
	}
	if got := ActualRecoveryOf(detail("shop/service/web", StateRecovery, 23*60), snapWith(), nil, now); got == nil || got.At != nil {
		t.Errorf("服务主体拿不到：%+v", got)
	}

	// 拿不到时说清为什么，并给风险回落的时刻（与页头「持续了多久」同一个终点）
	fell := start.Add(23 * time.Minute)
	for name, c := range map[string]struct {
		d      *IncidentDetail
		reason string
	}{
		"服务没有就绪状态":     {detail("shop/service/web", StateRecovery, 23*60), RecoveryUnknownNoReadyState},
		"入口没有就绪状态":     {detail("shop/ingress/web", StateStable, 23*60), RecoveryUnknownNoReadyState},
		"工作负载没看到重新就绪": {detail("shop/deployment/web", StateRecovery, 23*60), RecoveryUnknownNotObserved},
	} {
		if got := ActualRecoveryOf(c.d, snapWith(), nil, now); got == nil || got.At != nil || got.UnknownReason != c.reason || got.RiskFellAt == nil || !got.RiskFellAt.Equal(fell) {
			t.Errorf("%s：%+v", name, got)
		}
	}
	if got := ActualRecoveryOf(recovered, snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, ready)), nil, now); got.UnknownReason != "" {
		t.Errorf("拿到了就没有原因：%+v", got)
	}
	confirming := detail("shop/service/web", StateIncident, 38*60)
	confirming.Clearing = NewIncidentClearing(start.Add(20*time.Minute), start.Add(33*time.Minute), now)
	if got := ActualRecoveryOf(confirming, nil, nil, now); got.RiskFellAt == nil || !got.RiskFellAt.Equal(start.Add(20*time.Minute)) {
		t.Errorf("确认中：风险回落用回落的时刻：%+v", got)
	}

	ongoing := detail("shop/deployment/web", StateIncident, 38*60)
	if got := ActualRecoveryOf(ongoing, snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, ready)), nil, now); got != nil {
		t.Errorf("还没回落不给：%+v", got)
	}
	ongoing.Clearing = NewIncidentClearing(start.Add(23*time.Minute), start.Add(33*time.Minute), now)
	if got := ActualRecoveryOf(ongoing, snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, ready)), nil, now); got == nil || got.At == nil || !got.At.Equal(ready) {
		t.Errorf("已回落、确认中：%+v", got)
	}
}

// 失联关闭的事件不知道什么时候恢复：对象现在就绪、就绪时刻落在关闭之前，或进入恢复观察时记下过时刻，都不给恢复时刻
func TestActualRecoveryOf_LostClosed(t *testing.T) {
	start := time.Date(2026, 1, 1, 11, 2, 0, 0, time.UTC)
	ready, closed := start.Add(15*time.Minute), start.Add(35*time.Minute)
	snap := &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: modelv3.CommonMeta{Name: "web-7f", Namespace: "shop", OwnerKind: "Deployment", OwnerName: "web"}}},
		Pods:        []cluster.Pod{readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, ready)},
	}
	d := &IncidentDetail{}
	d.Subject, d.SubjectType, d.State, d.StartedAt, d.RoundStartedAt = "shop/deployment/web", "deployment", StateStable, start, start
	d.DurationS, d.ResolvedAt = int64(closed.Sub(start)/time.Second), &closed

	d.CloseReason = CloseReasonRecovered
	if got := ActualRecoveryOf(d, snap, nil, closed); got == nil || got.At == nil {
		t.Fatalf("对照：观察期满关闭的照常给：%+v", got)
	}
	d.CloseReason = CloseReasonStale
	for name, recorded := range map[string]*RecordedRecovery{"按现在的快照": nil, "记下过": {At: ready, Basis: ActualRecoveryPodsReady}} {
		if got := ActualRecoveryOf(d, snap, recorded, closed); got == nil || got.At != nil || got.Basis != "" || got.UnknownReason != RecoveryUnknownLost || got.RiskFellAt != nil {
			t.Errorf("%s：应写未知，实际 %+v", name, got)
		}
	}
}
