package postmortem

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// quickDetail 恢复观察中、默认要复盘的一起：累计异常 activeSeconds 秒，时间线里只有状态变化（没人认领、没方案）
func quickDetail(activeSeconds int64) *aiops.IncidentDetail {
	d := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateRecovery, Severity: "critical",
		StartedAt: t0, CreatedAt: t0.Add(time.Minute), DurationS: activeSeconds}}
	d.ActiveSeconds = activeSeconds
	d.Timeline = []*aiops.IncidentTimeline{{EventType: aiops.TimelineStateChange, Timestamp: t0.Add(time.Minute)}}
	return d
}

func recovered(s *Service, gone bool) {
	s.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "inc-1", ReachedIncident: true, SubjectGone: gone})
	s.wg.Wait()
}

// 很快自己恢复的：不自动起草，复盘标「不需要」并带原因码与门槛（不调模型，0 档也标）；人点起草照常，起草后原因码清掉
func TestPostmortem_QuickSelfRecoveryNotDrafted(t *testing.T) {
	for _, level := range []int{1, 0} {
		dr := &fakeDrafter{}
		s, _ := newService(t, quickDetail(120), dr, level)
		recovered(s, false)
		p, err := s.Get(context.Background(), "inc-1")
		if err != nil || dr.calls != 0 || p.Status != model.PostmortemSkipped || p.AutoSkipped == nil ||
			*p.AutoSkipped != (model.PostmortemAutoSkip{Reason: model.PostmortemSkipShortSelfRecovered, LimitSeconds: model.PostmortemQuickRecoverySeconds}) {
			t.Fatalf("档位 %d：很快自己恢复的标不需要：%+v %v calls=%d", level, p, err, dr.calls)
		}
		if level == 0 {
			continue
		}
		if _, err := s.Draft(context.Background(), "inc-1", toolbase.Actor{}, false); err != nil {
			t.Fatalf("人点起草照常：%v", err)
		}
		s.wg.Wait()
		if p, _ := s.Get(context.Background(), "inc-1"); dr.calls != 1 || p.Status != model.PostmortemDraft || p.AutoSkipped != nil {
			t.Errorf("起草后是稿、原因码清掉：%+v calls=%d", p, dr.calls)
		}
	}
}

// 对照：累计异常到了 5 分钟、有人认领或转交过、批准或执行过方案、因为对象被删而恢复、时长不知道的，照旧自动起草
func TestPostmortem_QuickRecoveryControlsStillDrafted(t *testing.T) {
	cases := map[string]func(d *aiops.IncidentDetail) bool{
		"正好 5 分钟": func(d *aiops.IncidentDetail) bool {
			d.ActiveSeconds = model.PostmortemQuickRecoverySeconds
			return false
		},
		"有人认领过": func(d *aiops.IncidentDetail) bool {
			d.Timeline = append(d.Timeline, &aiops.IncidentTimeline{EventType: aiops.TimelineClaimed})
			return false
		},
		"转交过": func(d *aiops.IncidentDetail) bool {
			d.Timeline = append(d.Timeline, &aiops.IncidentTimeline{EventType: aiops.TimelineHandedOff})
			return false
		},
		"批准过方案": func(d *aiops.IncidentDetail) bool {
			d.Timeline = append(d.Timeline, &aiops.IncidentTimeline{EventType: aiops.TimelinePlanApproved})
			return false
		},
		"执行过方案": func(d *aiops.IncidentDetail) bool {
			d.Timeline = append(d.Timeline, &aiops.IncidentTimeline{EventType: aiops.TimelinePlanExecuted})
			return false
		},
		"对象被删":      func(*aiops.IncidentDetail) bool { return true },
		"失联关闭时长不知道": func(d *aiops.IncidentDetail) bool { d.EndUnknown = true; return false },
		"时长没记下":     func(d *aiops.IncidentDetail) bool { d.ActiveSeconds = 0; return false },
	}
	for name, tweak := range cases {
		d := quickDetail(120)
		gone := tweak(d)
		dr := &fakeDrafter{}
		s, _ := newService(t, d, dr, 1)
		recovered(s, gone)
		if p, err := s.Get(context.Background(), "inc-1"); err != nil || dr.calls != 1 || p.Status != model.PostmortemDraft || p.AutoSkipped != nil {
			t.Errorf("%s：照旧自动起草：%+v %v calls=%d", name, p, err, dr.calls)
		}
	}
}

// 已有的复盘记录（稿、人标的不需要）不动；人标的「不需要」不带原因码
func TestPostmortem_QuickRecoveryLeavesExistingRows(t *testing.T) {
	dr := &fakeDrafter{}
	s, _ := newService(t, quickDetail(120), dr, 1)
	if _, err := s.Skip(context.Background(), "inc-1", "王"); err != nil {
		t.Fatal(err)
	}
	recovered(s, false)
	if p, _ := s.Get(context.Background(), "inc-1"); p.Status != model.PostmortemSkipped || p.AutoSkipped != nil || dr.calls != 0 {
		t.Errorf("人标的不需要照旧、不带原因码：%+v calls=%d", p, dr.calls)
	}
}

// 同一组里不是代表的：很快自己恢复的标「很快自己恢复」；不是很快恢复的标「同组已有代表的复盘」（都不起草，复盘在代表那一起）
func TestPostmortem_QuickRecoveryGroupMember(t *testing.T) {
	d := quickDetail(120)
	d.CoGroup = &aiops.IncidentCoGroup{ID: "inc-rep", Size: 7, Kind: model.CoGroupKindRelease}
	dr := &fakeDrafter{}
	s, _ := newService(t, d, dr, 1)
	recovered(s, false)
	if p, _ := s.Get(context.Background(), "inc-1"); p.Status != model.PostmortemSkipped || p.AutoSkipped == nil || p.GroupedWith != "inc-rep" || dr.calls != 0 {
		t.Errorf("组员很快自己恢复：%+v calls=%d", p, dr.calls)
	}
	if p, _ := s.Get(context.Background(), "inc-1"); p.AutoSkipped.Reason != model.PostmortemSkipShortSelfRecovered {
		t.Errorf("组员很快自己恢复的按很快恢复记：%+v", p.AutoSkipped)
	}
	long := quickDetail(900)
	long.CoGroup = &aiops.IncidentCoGroup{ID: "inc-rep", Size: 7, Kind: model.CoGroupKindRelease,
		Members: []aiops.IncidentLinkRef{{IncidentID: "inc-rep", Severity: "critical"}}}
	dr2 := &fakeDrafter{}
	s2, _ := newService(t, long, dr2, 1)
	recovered(s2, false)
	if p, _ := s2.Get(context.Background(), "inc-1"); p.Status != model.PostmortemSkipped || p.AutoSkipped == nil ||
		p.AutoSkipped.Reason != model.PostmortemSkipCoGroupRepresentative || dr2.calls != 0 {
		t.Errorf("组员不是很快恢复的：不起草、标同组已有代表：%+v calls=%d", p, dr2.calls)
	}
}
