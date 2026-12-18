package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/datahub/memory"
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

type recoveryEngine struct {
	chainEngine
	recorded *aiops.RecordedRecovery
}

func (e *recoveryEngine) IncidentRecordedRecovery(context.Context, string) *aiops.RecordedRecovery {
	return e.recorded
}

// 事件页头的「服务恢复」：进入恢复观察时记下了，之后主体的 Pod 被换掉（新 Pod 的就绪在异常结束之后）仍是记下的时刻；
// 改版前的事件（没记下）照旧按现在的快照取，取不到写未知
func TestIncidentDetail_ActualRecoveryPrefersRecorded(t *testing.T) {
	start := time.Date(2026, 1, 1, 11, 2, 0, 0, time.UTC)
	ready := start.Add(15 * time.Minute)
	replacedReady := start.Add(70 * time.Minute) // 后来一次发布换掉了 Pod
	detail := func() *aiops.IncidentDetail {
		d := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", Subject: "shop/deployment/web", SubjectType: "deployment",
			State: aiops.StateRecovery, StartedAt: start, DurationS: 23 * 60}}
		d.RoundStartedAt = start
		return d
	}
	store := memory.NewMemoryStore(time.Hour, time.Hour, time.Hour)
	if err := store.SetSnapshot("c1", &cluster.ClusterSnapshot{ClusterID: "c1",
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: modelv3.CommonMeta{Name: "web-8g", Namespace: "shop", OwnerKind: "Deployment", OwnerName: "web"}}},
		Pods:        []cluster.Pod{readyPod("shop", "web-8g-b", "ReplicaSet", "web-8g", true, replacedReady)},
	}); err != nil {
		t.Fatal(err)
	}

	engine := &recoveryEngine{chainEngine: chainEngine{detail: detail()}, recorded: &aiops.RecordedRecovery{At: ready, Basis: aiops.ActualRecoveryPodsReady}}
	got, err := NewAIOpsQuery(store, engine, nil, nil).GetAIOpsIncidentDetail(context.Background(), "inc-1")
	if err != nil || got == nil {
		t.Fatalf("详情：%v %v", got, err)
	}
	if r := got.ActualRecovery; r == nil || r.At == nil || !r.At.Equal(ready) || r.Basis != aiops.ActualRecoveryPodsReady {
		t.Fatalf("Pod 被换掉后仍是记下的时刻 %v，实际 %+v", ready, r)
	}

	// 改版前的事件：没记下 ⇒ 按现在的快照，新 Pod 的就绪在异常结束之后 ⇒ 未知
	engine = &recoveryEngine{chainEngine: chainEngine{detail: detail()}}
	got, err = NewAIOpsQuery(store, engine, nil, nil).GetAIOpsIncidentDetail(context.Background(), "inc-1")
	if err != nil || got == nil || got.ActualRecovery == nil || got.ActualRecovery.At != nil {
		t.Fatalf("没记下时照旧按快照、取不到写未知，实际 %+v %v", got.ActualRecovery, err)
	}

	// 记下的不在这一轮异常期间（例：复发后上一段的还没删掉）⇒ 不用它，按快照
	engine = &recoveryEngine{chainEngine: chainEngine{detail: detail()}, recorded: &aiops.RecordedRecovery{At: start.Add(-time.Hour), Basis: aiops.ActualRecoveryPodsReady}}
	got, _ = NewAIOpsQuery(store, engine, nil, nil).GetAIOpsIncidentDetail(context.Background(), "inc-1")
	if got.ActualRecovery == nil || got.ActualRecovery.At != nil {
		t.Fatalf("记下的不在这一轮里时不用，实际 %+v", got.ActualRecovery)
	}
}
