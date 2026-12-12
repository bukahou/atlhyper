package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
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
	detail := func(subject string, state aiops.EntityState, durationS int64) *aiops.IncidentDetail {
		d := &aiops.IncidentDetail{}
		d.Subject, d.State, d.StartedAt, d.DurationS = subject, state, start, durationS
		_, d.SubjectType, _ = aiops.SplitEntityKey(subject)
		d.RoundStartedAt = start
		return d
	}
	recovered := detail("shop/deployment/web", aiops.StateRecovery, 23*60)

	got := actualRecoveryOf(recovered, snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, ready)), now)
	if got == nil || got.At == nil || !got.At.Equal(ready) || got.Basis != aiops.ActualRecoveryPodsReady {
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
		if got := actualRecoveryOf(recovered, snap, now); got == nil || got.At != nil || got.Basis != "" {
			t.Errorf("%s：应写未知，实际 %+v", name, got)
		}
	}

	pod := detail("shop/pod/web-7f-a", aiops.StateStable, 23*60)
	if got := actualRecoveryOf(pod, snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, ready)), now); got == nil || got.At == nil || got.Basis != aiops.ActualRecoveryPodReady {
		t.Errorf("Pod 主体：%+v", got)
	}
	if got := actualRecoveryOf(detail("shop/service/web", aiops.StateRecovery, 23*60), snapWith(), now); got == nil || got.At != nil {
		t.Errorf("服务主体拿不到：%+v", got)
	}

	ongoing := detail("shop/deployment/web", aiops.StateIncident, 38*60)
	if got := actualRecoveryOf(ongoing, snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, ready)), now); got != nil {
		t.Errorf("还没回落不给：%+v", got)
	}
	ongoing.Clearing = aiops.NewIncidentClearing(start.Add(23*time.Minute), start.Add(33*time.Minute), now)
	if got := actualRecoveryOf(ongoing, snapWith(readyPod("shop", "web-7f-a", "ReplicaSet", "web-7f", true, ready)), now); got == nil || got.At == nil || !got.At.Equal(ready) {
		t.Errorf("已回落、确认中：%+v", got)
	}
}
