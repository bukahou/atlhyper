package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/shared/aiops"
)

func probeCreated(id, host string, at time.Time) aiops.IncidentTransition {
	return aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: id, ClusterID: "c1", SubjectKey: "_cluster/host/" + host,
		FromState: aiops.StateHealthy, ToState: aiops.StateWarning, Severity: "high", At: at,
		Detector: &aiops.DetectorTrigger{Key: "probe_unreachable", Target: host, Value: 3}}
}

// 同一项自带检测同一时刻在 3 个域名上开立：归成一组落库（详情里看得到组与代表），组员发给订阅者；
// 重启后从库里放回：组员再发一次、窗口内开立的同类事件照样加入、组里其余的不自动调查
func TestCoGroups_FormPersistAndSurviveRestart(t *testing.T) {
	repo := openIncidentRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	e := newIncidentEngine(repo)
	e.coGroups = cogroup.NewTracker()
	var members []aiops.IncidentCoGroupMember
	e.SubscribeCoGroups(func(m aiops.IncidentCoGroupMember) { members = append(members, m) })
	for _, x := range []struct{ id, host string }{{"inc-b", "b.example.com"}, {"inc-a", "a.example.com"}, {"inc-c", "c.example.com"}} {
		e.OnTransition(ctx, probeCreated(x.id, x.host, now), nil)
	}
	if len(members) != 3 || members[0].GroupID != "inc-a" {
		t.Fatalf("3 起成组、代表是主体键最小的那一起，各发一条：%+v", members)
	}
	d, _ := e.GetIncidentDetail(ctx, "inc-c")
	if d == nil || d.CoGroup == nil || d.CoGroup.ID != "inc-a" || d.CoGroup.Representative || d.CoGroup.Size != 3 || len(d.CoGroup.Members) != 3 {
		t.Fatalf("详情里的组：%+v", d)
	}
	if rep, _ := e.GetIncidentDetail(ctx, "inc-a"); rep.CoGroup == nil || !rep.CoGroup.Representative {
		t.Errorf("代表：%+v", rep.CoGroup)
	}
	if h := e.CoGroupHold("inc-b"); h.GroupID != "inc-a" || h.Representative || !h.Until.IsZero() {
		t.Errorf("组里其余的不等、不是代表：%+v", h)
	}

	restarted := newIncidentEngine(repo)
	restarted.coGroups = cogroup.NewTracker()
	var again []aiops.IncidentCoGroupMember
	restarted.SubscribeCoGroups(func(m aiops.IncidentCoGroupMember) { again = append(again, m) })
	restarted.reloadCoGroups()
	if len(again) != 3 {
		t.Errorf("重启后没关闭的组员再发一次：%+v", again)
	}
	if h := restarted.CoGroupHold("inc-c"); h.GroupID != "inc-a" || h.Representative {
		t.Errorf("重启后组还在：%+v", h)
	}
	restarted.OnTransition(ctx, probeCreated("inc-d", "d.example.com", now.Add(30*time.Second)), nil)
	if d, _ := restarted.GetIncidentDetail(ctx, "inc-d"); d == nil || d.CoGroup == nil || d.CoGroup.ID != "inc-a" || d.CoGroup.Size != 4 {
		t.Errorf("重启后窗口内开立的加入原来的组：%+v", d)
	}
	restarted.OnTransition(ctx, aiops.IncidentTransition{Kind: aiops.TransitionClosed, IncidentID: "inc-d", ClusterID: "c1", At: now.Add(time.Hour)}, nil)
	if h := restarted.CoGroupHold("inc-d"); h.GroupID != "" {
		t.Errorf("关闭后不再记着：%+v", h)
	}
}

// 组员的事件关闭：发给订阅者一条「关闭了」（带组），之后不再记着；不在组里的关闭不发
func TestCoGroups_ClosedMemberPublished(t *testing.T) {
	repo := openIncidentRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	e := newIncidentEngine(repo)
	e.coGroups = cogroup.NewTracker()
	var got []aiops.IncidentCoGroupMember
	e.SubscribeCoGroups(func(m aiops.IncidentCoGroupMember) { got = append(got, m) })
	for _, x := range []struct{ id, host string }{{"inc-a", "a.example.com"}, {"inc-b", "b.example.com"}, {"inc-c", "c.example.com"}} {
		e.OnTransition(ctx, probeCreated(x.id, x.host, now), nil)
	}
	e.OnTransition(ctx, probeCreated("inc-z", "z.example.com", now.Add(time.Hour)), nil)
	got = nil
	e.OnTransition(ctx, aiops.IncidentTransition{Kind: aiops.TransitionClosed, IncidentID: "inc-b", ClusterID: "c1", At: now.Add(2 * time.Hour)}, nil)
	e.OnTransition(ctx, aiops.IncidentTransition{Kind: aiops.TransitionClosedStale, IncidentID: "inc-z", ClusterID: "c1", At: now.Add(2 * time.Hour)}, nil)
	if len(got) != 1 || got[0].IncidentID != "inc-b" || got[0].GroupID != "inc-a" || !got[0].Closed {
		t.Errorf("组员关闭发一条（带组），不在组里的不发：%+v", got)
	}
}
