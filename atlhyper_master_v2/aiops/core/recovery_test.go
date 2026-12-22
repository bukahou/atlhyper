package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/datahub/memory"
	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func recoverySnap(rs, pod string, ready bool, at time.Time) *cluster.ClusterSnapshot {
	status := "False"
	if ready {
		status = "True"
	}
	return &cluster.ClusterSnapshot{ClusterID: "c1",
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: modelv3.CommonMeta{Name: rs, Namespace: "shop", OwnerKind: "Deployment", OwnerName: "web"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: pod, OwnerKind: "ReplicaSet", OwnerName: rs},
			Status: cluster.PodStatus{Conditions: []cluster.PodCondition{{Type: "Ready", Status: status, LastTransitionTime: at.UTC().Format(time.RFC3339)}}}}},
	}
}

// 进入恢复观察时按这时的快照记下服务恢复时刻；之后换了快照（Pod 被换掉）不变；复发时删掉；
// 进入恢复观察时还有 Pod 没就绪的不记；因主体被删进入恢复观察的不记
func TestEngine_RecordsRecoveryWhenRecoveryStarts(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC)
	ready := t0.Add(15 * time.Minute)
	store := memory.NewMemoryStore(time.Hour, time.Hour, time.Hour)
	e := newIncidentEngine(openIncidentRepo(t))
	e.store = store

	const id, subject = "inc-r1", "shop/deployment/web"
	tr := func(kind aiops.TransitionKind, from, to aiops.EntityState, at time.Time) aiops.IncidentTransition {
		return aiops.IncidentTransition{Kind: kind, IncidentID: id, ClusterID: "c1", SubjectKey: subject, RootCause: subject,
			FromState: from, ToState: to, Severity: "high", RFinal: 0.8, PeakRisk: 0.8, EpisodeStartedAt: t0, At: at}
	}
	risk := &aiops.SubjectRisk{SubjectKey: subject, RFinal: 0.8}
	e.OnTransition(ctx, tr(aiops.TransitionCreated, aiops.StateHealthy, aiops.StateIncident, t0), risk)
	if got := e.IncidentRecordedRecovery(ctx, id); got != nil {
		t.Fatalf("还没进入恢复观察不应有记录：%+v", got)
	}

	if err := store.SetSnapshot("c1", recoverySnap("web-7f", "web-7f-a", true, ready)); err != nil {
		t.Fatal(err)
	}
	e.OnTransition(ctx, tr(aiops.TransitionRecoveryStarted, aiops.StateIncident, aiops.StateRecovery, t0.Add(20*time.Minute)), risk)
	got := e.IncidentRecordedRecovery(ctx, id)
	if got == nil || !got.At.Equal(ready) || got.Basis != aiops.ActualRecoveryPodsReady {
		t.Fatalf("进入恢复观察时记下 Pod 都就绪的时刻 %v，实际 %+v", ready, got)
	}

	// Pod 被换掉：记下的不变（读的是库，不是快照）
	if err := store.SetSnapshot("c1", recoverySnap("web-8g", "web-8g-b", true, t0.Add(90*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if got := e.IncidentRecordedRecovery(ctx, id); got == nil || !got.At.Equal(ready) {
		t.Fatalf("Pod 被换掉后仍是记下的时刻，实际 %+v", got)
	}

	// 复发：删掉上一段的；这一次进入恢复观察时有 Pod 没就绪 ⇒ 不记
	e.OnTransition(ctx, tr(aiops.TransitionRecurred, aiops.StateRecovery, aiops.StateWarning, t0.Add(100*time.Minute)), risk)
	if got := e.IncidentRecordedRecovery(ctx, id); got != nil {
		t.Fatalf("复发后上一段记下的应删掉，实际 %+v", got)
	}
	if err := store.SetSnapshot("c1", recoverySnap("web-8g", "web-8g-b", false, t0.Add(101*time.Minute))); err != nil {
		t.Fatal(err)
	}
	e.OnTransition(ctx, tr(aiops.TransitionRecoveryStarted, aiops.StateWarning, aiops.StateRecovery, t0.Add(110*time.Minute)), risk)
	if got := e.IncidentRecordedRecovery(ctx, id); got != nil {
		t.Fatalf("有 Pod 没就绪时不记，实际 %+v", got)
	}

	// 因主体被删进入恢复观察：不记（快照里即使有同名的就绪 Pod）
	e.OnTransition(ctx, tr(aiops.TransitionRecurred, aiops.StateRecovery, aiops.StateWarning, t0.Add(120*time.Minute)), risk)
	if err := store.SetSnapshot("c1", recoverySnap("web-8g", "web-8g-b", true, t0.Add(121*time.Minute))); err != nil {
		t.Fatal(err)
	}
	gone := tr(aiops.TransitionRecoveryStarted, aiops.StateWarning, aiops.StateRecovery, t0.Add(130*time.Minute))
	gone.SubjectGone = true
	e.OnTransition(ctx, gone, risk)
	if got := e.IncidentRecordedRecovery(ctx, id); got != nil {
		t.Fatalf("主体被删进入恢复观察时不记，实际 %+v", got)
	}
}
