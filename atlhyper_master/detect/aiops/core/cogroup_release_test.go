package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// fakeReleases 每个工作负载的发布（时刻与哪次发布）
type fakeReleases map[string][]struct {
	at time.Time
	r  aiops.SyncedRelease
}

func (f fakeReleases) SyncedReleaseOf(_ context.Context, _, key string, from, to time.Time) (*aiops.SyncedRelease, error) {
	var found *aiops.SyncedRelease
	for _, rel := range f[key] {
		if !rel.at.Before(from) && !rel.at.After(to) {
			r := rel.r
			found = &r
		}
	}
	return found, nil
}

func (f fakeReleases) LastRolloutAt(context.Context, string, string, time.Time, time.Time) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

func (f fakeReleases) add(key string, at time.Time, app, rev string) {
	f[key] = append(f[key], struct {
		at time.Time
		r  aiops.SyncedRelease
	}{at, aiops.SyncedRelease{Origin: "argocd", App: app, Revision: rev}})
}

func workloadCreated(id, name string, startedAt, at time.Time) aiops.IncidentTransition {
	key := "shop/deployment/" + name
	return aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: id, ClusterID: "c1", SubjectKey: key, RootCause: key,
		Members: []string{key}, FromState: aiops.StateHealthy, ToState: aiops.StateWarning, Severity: "medium", EpisodeStartedAt: startedAt, At: at,
		Problem: &aiops.IncidentProblem{Signal: aiops.SignalWorkloadUnavailable}}
}

// 同一次同步（同一个应用、同一个提交）发布的 7 个工作负载各开一起：归成一组，代表是最早开立的，组里带是哪一次发布；
// 对照：同一时刻但提交不同的、同一个提交但开立相隔很久的、开始前没有同步带来的发布的，都不归进来
func TestCoGroups_SameReleaseFromStateMachine(t *testing.T) {
	repo := openIncidentRepo(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	releases := fakeReleases{}
	e := newIncidentEngine(repo)
	e.coGroups = cogroup.NewTracker()
	e.releases = releases
	var members []aiops.IncidentCoGroupMember
	e.SubscribeCoGroups(func(m aiops.IncidentCoGroupMember) { members = append(members, m) })

	names := []string{"svc-1", "svc-2", "svc-3", "svc-4", "svc-5", "svc-6", "svc-7"}
	for _, name := range names {
		releases.add("shop/deployment/"+name, base, "shop", "abc1234")
	}
	releases.add("shop/deployment/other-1", base, "shop", "def5678")
	releases.add("shop/deployment/other-2", base, "shop", "0123abc")
	releases.add("shop/deployment/late", base.Add(28*time.Minute), "shop", "abc1234")

	start := base.Add(time.Minute)
	for i, name := range names {
		e.OnTransition(ctx, workloadCreated("inc-"+name, name, start, start.Add(2*time.Minute+time.Duration(i)*10*time.Second)), nil)
	}
	e.OnTransition(ctx, workloadCreated("inc-other-1", "other-1", start, start.Add(2*time.Minute)), nil)
	e.OnTransition(ctx, workloadCreated("inc-other-2", "other-2", start, start.Add(2*time.Minute)), nil)
	e.OnTransition(ctx, workloadCreated("inc-late", "late", base.Add(29*time.Minute), base.Add(31*time.Minute)), nil)
	e.OnTransition(ctx, workloadCreated("inc-plain", "plain", start, start.Add(2*time.Minute)), nil)

	if len(members) != 7 {
		t.Fatalf("同一次发布的 7 起归成一组：%+v", members)
	}
	want := cogroup.ReleaseRule(aiops.SyncedRelease{Origin: "argocd", App: "shop", Revision: "abc1234"})
	for _, m := range members {
		if m.GroupID != "inc-svc-1" || m.Rule != want {
			t.Errorf("代表是最早开立的，组员带发布的规则：%+v", m)
		}
	}
	d, _ := e.GetIncidentDetail(ctx, "inc-svc-5")
	if d == nil || d.CoGroup == nil || d.CoGroup.ID != "inc-svc-1" || d.CoGroup.Kind != model.CoGroupKindRelease ||
		d.CoGroup.WindowSeconds != model.ReleaseGroupWindowSeconds || d.CoGroup.Size != 7 ||
		d.CoGroup.Release == nil || *d.CoGroup.Release != (aiops.SyncedRelease{Origin: "argocd", App: "shop", Revision: "abc1234"}) {
		t.Fatalf("详情里的组带种类与是哪一次发布：%+v", d.CoGroup)
	}
	for _, id := range []string{"inc-other-1", "inc-other-2", "inc-late", "inc-plain"} {
		if other, _ := e.GetIncidentDetail(ctx, id); other == nil || other.CoGroup != nil {
			t.Errorf("%s 不归组：%+v", id, other)
		}
	}
	if h := e.CoGroupHold("inc-svc-1"); !h.Representative || h.Kind != model.CoGroupKindRelease || h.Until.After(start.Add(3*time.Minute)) {
		t.Errorf("代表只等 settle，不等整个窗口：%+v", h)
	}
	if h := e.CoGroupHold("inc-svc-3"); h.GroupID != "inc-svc-1" || h.Representative || h.Kind != model.CoGroupKindRelease {
		t.Errorf("组员：%+v", h)
	}

	// 重启后放回：没关闭的组员再发一次，带完整的发布规则；之后窗口内同一次发布的加入原来的组
	restarted := newIncidentEngine(repo)
	restarted.coGroups = cogroup.NewTracker()
	restarted.releases = releases
	var again []aiops.IncidentCoGroupMember
	restarted.SubscribeCoGroups(func(m aiops.IncidentCoGroupMember) { again = append(again, m) })
	restarted.reloadCoGroups()
	if len(again) != 7 || again[0].Rule != want || !again[0].Restored {
		t.Errorf("重启后组员再发、带发布的规则：%+v", again)
	}
}

// 代表恢复关闭而别的没恢复：别的那几起照旧在组里、照旧进行；代表关闭不改它们的状态
func TestCoGroups_ReleaseRepresentativeClosesFirst(t *testing.T) {
	repo := openIncidentRepo(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	releases := fakeReleases{}
	releases.add("shop/deployment/svc-1", base, "shop", "abc1234")
	releases.add("shop/deployment/svc-2", base, "shop", "abc1234")
	e := newIncidentEngine(repo)
	e.coGroups = cogroup.NewTracker()
	e.releases = releases
	var members []aiops.IncidentCoGroupMember
	e.SubscribeCoGroups(func(m aiops.IncidentCoGroupMember) { members = append(members, m) })
	start := base.Add(time.Minute)
	e.OnTransition(ctx, workloadCreated("inc-1", "svc-1", start, start.Add(2*time.Minute)), nil)
	e.OnTransition(ctx, workloadCreated("inc-2", "svc-2", start, start.Add(2*time.Minute+20*time.Second)), nil)
	e.OnTransition(ctx, aiops.IncidentTransition{Kind: aiops.TransitionClosed, IncidentID: "inc-1", ClusterID: "c1", SubjectKey: "shop/deployment/svc-1",
		FromState: aiops.StateRecovery, ToState: aiops.StateStable, At: start.Add(20 * time.Minute)}, nil)
	if len(members) != 3 || !members[2].Closed || members[2].IncidentID != "inc-1" {
		t.Fatalf("代表关闭发给订阅者：%+v", members)
	}
	if h := e.CoGroupHold("inc-2"); h.GroupID != "inc-1" || h.Kind != model.CoGroupKindRelease {
		t.Errorf("别的那一起仍在组里：%+v", h)
	}
	d, _ := e.GetIncidentDetail(ctx, "inc-2")
	if d == nil || d.State != aiops.StateWarning || d.ResolvedAt != nil || d.CoGroup == nil || d.CoGroup.Size != 2 {
		t.Errorf("别的那一起照旧进行：%+v", d)
	}
}

// 改版前就有的组（副本组）读出来照旧：种类与窗口不变、没有 release；主体有同步带来的发布但已在副本组里的，不改归发布组
func TestCoGroups_ExistingReplicaGroupUnchanged(t *testing.T) {
	repo := openIncidentRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	e := newIncidentEngine(repo)
	e.coGroups = cogroup.NewTracker()
	e.store = replicaSnapStore{snap: &cluster.ClusterSnapshot{Pods: []cluster.Pod{killedPod("cache-0", "cache"), killedPod("cache-1", "cache")}}}
	e.OnTransition(ctx, podCrashCreated("inc-1", "cache-0", now), nil)
	e.OnTransition(ctx, podCrashCreated("inc-2", "cache-1", now.Add(time.Minute)), nil)

	restarted := newIncidentEngine(repo)
	restarted.coGroups = cogroup.NewTracker()
	restarted.releases = fakeReleases{}
	restarted.reloadCoGroups()
	d, _ := restarted.GetIncidentDetail(ctx, "inc-2")
	if d == nil || d.CoGroup == nil || d.CoGroup.Kind != model.CoGroupKindReplicas || d.CoGroup.WindowSeconds != model.ReplicaGroupWindowSeconds || d.CoGroup.Release != nil {
		t.Fatalf("已有的副本组读出来照旧：%+v", d.CoGroup)
	}
	if h := restarted.CoGroupHold("inc-2"); h.GroupID != "inc-1" || h.Kind != model.CoGroupKindReplicas {
		t.Errorf("放回后仍是副本组：%+v", h)
	}
}
