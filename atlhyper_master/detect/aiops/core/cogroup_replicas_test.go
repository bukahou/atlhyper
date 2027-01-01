package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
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
	d, _ := e.GetIncidentDetail(ctx, "inc-2")
	if d == nil || d.CoGroup == nil || d.CoGroup.ID != "inc-1" || d.CoGroup.Kind != model.CoGroupKindReplicas || d.CoGroup.WindowSeconds != model.ReplicaGroupWindowSeconds {
		t.Fatalf("详情里的组：%+v", d.CoGroup)
	}
	if other, _ := e.GetIncidentDetail(ctx, "inc-3"); other.CoGroup != nil {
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

// 重启不改变归组的结果：重启前开立、还没归组的状态机事件，重启后与窗口内开立的同规则事件照样归成一组；
// 窗口外的、容器名不同的不归；放回的组员带完整的规则（不是只认得出是副本组）
func TestCoGroups_ReplicaRuleSurvivesRestart(t *testing.T) {
	repo := openIncidentRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	snap := replicaSnapStore{snap: &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		killedPod("cache-0", "cache"), killedPod("cache-1", "cache"), killedPod("cache-2", "cache"), killedPod("web-0", "web"), killedPod("old-0", "old"), killedPod("old-1", "old"),
	}}}
	fresh := func() (*engine, *[]aiops.IncidentCoGroupMember) {
		e := newIncidentEngine(repo)
		e.coGroups = cogroup.NewTracker()
		e.store = snap
		var got []aiops.IncidentCoGroupMember
		e.SubscribeCoGroups(func(m aiops.IncidentCoGroupMember) { got = append(got, m) })
		return e, &got
	}
	before, _ := fresh()
	before.OnTransition(ctx, podCrashCreated("inc-1", "cache-0", now.Add(-20*time.Minute)), nil)
	before.OnTransition(ctx, podCrashCreated("inc-old", "old-0", now.Add(-50*time.Minute)), nil)

	after, members := fresh()
	after.reloadCoGroups()
	after.OnTransition(ctx, podCrashCreated("inc-2", "cache-1", now), nil)
	after.OnTransition(ctx, podCrashCreated("inc-3", "web-0", now), nil)
	after.OnTransition(ctx, podCrashCreated("inc-late", "old-1", now), nil)

	d, _ := after.GetIncidentDetail(ctx, "inc-2")
	if d == nil || d.CoGroup == nil || d.CoGroup.ID != "inc-1" || d.CoGroup.Kind != model.CoGroupKindReplicas {
		t.Fatalf("重启前开立的与重启后开立的同规则事件成组：%+v", d)
	}
	want := cogroup.ReplicaRule("shop", "StoreCluster", aiops.SignalContainerCrash, "OOMKilled", "cache")
	if len(*members) != 2 || (*members)[0].Rule != want {
		t.Errorf("组成时发给订阅者，带完整规则：%+v", *members)
	}
	for _, id := range []string{"inc-3", "inc-late", "inc-old"} {
		if other, _ := after.GetIncidentDetail(ctx, id); other == nil || other.CoGroup != nil {
			t.Errorf("%s：容器名不同、窗口外的不成组：%+v", id, other)
		}
	}

	again, restored := fresh()
	again.reloadCoGroups()
	if len(*restored) != 2 {
		t.Fatalf("再重启：组员放回：%+v", *restored)
	}
	for _, m := range *restored {
		if m.Rule != want || !m.Restored {
			t.Errorf("放回的组员带完整规则：%+v", m)
		}
	}
	again.OnTransition(ctx, podCrashCreated("inc-4", "cache-2", now.Add(time.Minute)), nil)
	if d, _ := again.GetIncidentDetail(ctx, "inc-4"); d == nil || d.CoGroup == nil || d.CoGroup.ID != "inc-1" || d.CoGroup.Size != 3 {
		t.Errorf("再重启后窗口内同规则的加入原来的组：%+v", d)
	}
}

// 只有同一个工作负载的副本才算「同一组副本」：两个不相干的工作负载容器碰巧都叫 app、都内存撑满，各是各的事；
// 由自定义资源管着的副本各是各的主体，按管它们的资源种类认；没有人管的 Pod 认不出是不是一组，不归
func TestCoGroups_ReplicasOfSameWorkloadOnly(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	owned := func(kind string) cluster.PodSummary { return cluster.PodSummary{Namespace: "shop", OwnerKind: kind} }
	for _, c := range []struct {
		name     string
		owners   [2]cluster.PodSummary
		subjects [2]string // 空 = 主体就是那个 Pod
		want     int
	}{
		{"两个 Deployment", [2]cluster.PodSummary{owned("ReplicaSet"), owned("ReplicaSet")}, [2]string{"shop/deployment/cart", "shop/deployment/report"}, 0},
		{"Deployment 与 StatefulSet", [2]cluster.PodSummary{owned("ReplicaSet"), owned("StatefulSet")}, [2]string{"shop/deployment/cart", "shop/statefulset/queue"}, 0},
		{"同一种自定义资源管的两个副本", [2]cluster.PodSummary{owned("StoreCluster"), owned("StoreCluster")}, [2]string{}, 2},
		{"不同的自定义资源管的", [2]cluster.PodSummary{owned("StoreCluster"), owned("QueueCluster")}, [2]string{}, 0},
		{"没有人管的两个 Pod", [2]cluster.PodSummary{owned(""), owned("")}, [2]string{}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newIncidentEngine(openIncidentRepo(t))
			e.coGroups = cogroup.NewTracker()
			grouped, snap := 0, &cluster.ClusterSnapshot{}
			e.SubscribeCoGroups(func(aiops.IncidentCoGroupMember) { grouped++ })
			var changes []aiops.IncidentTransition
			for i, pod := range []string{"one-0", "two-0"} {
				p := killedPod(pod, "app")
				p.Summary.OwnerKind = c.owners[i].OwnerKind
				snap.Pods = append(snap.Pods, p)
				tr := podCrashCreated("inc-"+pod, pod, now.Add(time.Duration(i)*time.Minute))
				if c.subjects[i] != "" {
					tr.SubjectKey = c.subjects[i]
				}
				changes = append(changes, tr)
			}
			e.store = replicaSnapStore{snap: snap}
			for _, tr := range changes {
				e.OnTransition(e.bgCtx, tr, nil)
			}
			if grouped != c.want {
				t.Errorf("归进一组 %d 起，应为 %d", grouped, c.want)
			}
		})
	}
}
