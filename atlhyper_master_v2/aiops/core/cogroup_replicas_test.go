package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/cogroup"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

type replicaSnapStore struct {
	datahub.Store
	snap *cluster.ClusterSnapshot
}

func (s replicaSnapStore) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return s.snap, nil }

func killedPod(name, container string) cluster.Pod {
	return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name, OwnerKind: "StoreCluster", OwnerName: name},
		Containers: []cluster.PodContainerDetail{
			{Name: "sidecar", State: "running"},
			{Name: container, State: "running", RestartCount: 1, LastTerminationReason: "OOMKilled"},
		}}
}

func podCrashCreated(id, pod string, at time.Time) aiops.IncidentTransition {
	key := "shop/pod/" + pod
	return aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: id, ClusterID: "c1", SubjectKey: key, RootCause: key,
		Members: []string{key}, FromState: aiops.StateHealthy, ToState: aiops.StateWarning, Severity: "medium", At: at,
		Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "OOMKilled"}}
}

// 风险状态机开的事件：同命名空间、同一种信号与原因、同一个容器名（按快照认出被结束的那个容器）30 分钟内 2 起归成一组；
// 容器名不同的不归；详情里的组带种类与窗口
func TestCoGroups_ReplicasFromStateMachine(t *testing.T) {
	repo := openIncidentRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	e := newIncidentEngine(repo)
	e.coGroups = cogroup.NewTracker()
	e.store = replicaSnapStore{snap: &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		killedPod("cache-0", "cache"), killedPod("cache-1", "cache"), killedPod("web-0", "web"),
	}}}
	var members []aiops.IncidentCoGroupMember
	e.SubscribeCoGroups(func(m aiops.IncidentCoGroupMember) { members = append(members, m) })

	e.OnTransition(ctx, podCrashCreated("inc-1", "cache-0", now), nil)
	e.OnTransition(ctx, podCrashCreated("inc-2", "cache-1", now.Add(8*time.Minute)), nil)
	e.OnTransition(ctx, podCrashCreated("inc-3", "web-0", now.Add(9*time.Minute)), nil)

	if len(members) != 2 || members[0].GroupID != "inc-1" || members[1].IncidentID != "inc-2" {
		t.Fatalf("容器名相同的两起成组，代表是先开立的：%+v", members)
	}
	if !cogroup.IsReplicaRule(members[0].Rule) {
		t.Errorf("组员带副本组的规则：%q", members[0].Rule)
	}
	d := e.GetIncidentDetail(ctx, "inc-2")
	if d == nil || d.CoGroup == nil || d.CoGroup.ID != "inc-1" || d.CoGroup.Kind != model.CoGroupKindReplicas || d.CoGroup.WindowSeconds != model.ReplicaGroupWindowSeconds {
		t.Fatalf("详情里的组：%+v", d.CoGroup)
	}
	if other := e.GetIncidentDetail(ctx, "inc-3"); other.CoGroup != nil {
		t.Errorf("容器名不同的不归组：%+v", other.CoGroup)
	}
	if h := e.CoGroupHold("inc-1"); !h.Representative || h.Until.After(now.Add(time.Minute)) {
		t.Errorf("副本组的代表不等 30 分钟：%+v", h)
	}

	// 重启后放回：没关闭的组员再发一次，规则认得出是副本组（通知照副本组写）
	restarted := newIncidentEngine(repo)
	restarted.coGroups = cogroup.NewTracker()
	var again []aiops.IncidentCoGroupMember
	restarted.SubscribeCoGroups(func(m aiops.IncidentCoGroupMember) { again = append(again, m) })
	restarted.reloadCoGroups()
	if len(again) != 2 || !cogroup.IsReplicaRule(again[0].Rule) {
		t.Errorf("重启后组员再发、认得出是副本组：%+v", again)
	}
}
