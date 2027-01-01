package incident

import (
	"context"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 恢复后稳定够久另开一起：旧的关闭（已恢复）并在时间线记一条「另开了一起」，新的记下前一起；两边的详情互相指得到
func TestApplyTransition_ReopenLinksBothWays(t *testing.T) {
	s, _ := openSQLiteStore(t)
	ctx := context.Background()
	risk := workloadRisk(podRisk(podA, 0.6))
	t0 := transitionEpoch
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, t0, risk), risk)
	s.ApplyTransition(ctx, change(aiops.TransitionEscalated, t0, risk), risk)
	recovered := t0.Add(7 * time.Minute)
	s.ApplyTransition(ctx, change(aiops.TransitionRecoveryStarted, recovered, nil), nil)

	newStart := recovered.Add(4 * time.Hour)
	opened := newStart.Add(2 * time.Minute)
	s.ApplyTransition(ctx, change(aiops.TransitionClosed, opened, nil, func(tr *aiops.IncidentTransition) {
		tr.NextIncidentID, tr.StableSeconds = "inc-2", int64(4*time.Hour/time.Second)
	}), nil)
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, opened, risk, func(tr *aiops.IncidentTransition) {
		tr.IncidentID, tr.PreviousIncidentID, tr.EpisodeStartedAt = "inc-2", "inc-1", newStart
	}), risk)

	old, _ := s.GetIncident(ctx, "inc-1")
	if old.State != aiops.StateStable || old.CloseReason != aiops.CloseReasonRecovered || old.ResolvedAt == nil || !old.ResolvedAt.Equal(opened) ||
		old.DurationS != int64(7*time.Minute/time.Second) {
		t.Errorf("旧的一起按已恢复关闭、异常时长仍是那 7 分钟：%+v", old.Incident)
	}
	var last aiops.IncidentTimelineItem
	for _, it := range old.TimelineView {
		if it.Kind == aiops.TimelineItemFollowedBy {
			last = it
		}
	}
	if last.Kind != aiops.TimelineItemFollowedBy || last.FollowedBy == nil || last.FollowedBy.NextIncidentID != "inc-2" ||
		last.FollowedBy.StableSeconds != int64(4*time.Hour/time.Second) || last.FollowedBy.RecurWithinSeconds != model.IncidentRecurWithinSeconds {
		t.Errorf("旧的一起时间线写明为什么结束：%+v", last)
	}
	if old.Previous != nil || old.Next == nil || old.Next.ID != "inc-2" || !old.Next.StartedAt.Equal(newStart) || old.Next.EndedAt != nil ||
		old.Next.GapSeconds == nil || *old.Next.GapSeconds != int64(4*time.Hour/time.Second) {
		t.Errorf("旧的一起指到后一起：prev=%+v next=%+v", old.Previous, old.Next)
	}

	nw, _ := s.GetIncident(ctx, "inc-2")
	if nw.Next != nil || nw.Previous == nil || nw.Previous.ID != "inc-1" || !nw.Previous.StartedAt.Equal(t0) ||
		nw.Previous.EndedAt == nil || !nw.Previous.EndedAt.Equal(recovered) || nw.Previous.GapSeconds == nil || *nw.Previous.GapSeconds != int64(4*time.Hour/time.Second) {
		t.Errorf("新的一起指到前一起：prev=%+v next=%+v", nw.Previous, nw.Next)
	}
}

// 复发：时间线里「复发」记在这一段开始出问题的时刻（不是判定的时刻），按段算的开始与之一致
func TestApplyTransition_RecurrenceAtEpisodeStart(t *testing.T) {
	s, repo := openSQLiteStore(t)
	ctx := context.Background()
	risk := workloadRisk(podRisk(podA, 0.6))
	t0 := transitionEpoch
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, t0, risk), risk)
	s.ApplyTransition(ctx, change(aiops.TransitionRecoveryStarted, t0.Add(7*time.Minute), nil), nil)
	segment := t0.Add(30 * time.Minute)
	s.ApplyTransition(ctx, change(aiops.TransitionRecurred, segment.Add(5*time.Minute), risk, func(tr *aiops.IncidentTransition) {
		tr.Recurrence, tr.EpisodeStartedAt = 1, segment
	}), risk)

	d := loadDetail(t, s)
	if !d.LastActiveAt.Equal(segment) || d.Episodes != 2 {
		t.Errorf("这一段的开始：%v（第 %d 段）", d.LastActiveAt, d.Episodes)
	}
	rows, err := repo.GetTimeline(ctx, "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	segs := SegmentsOf(d.Incident, rows)
	if len(segs) != 2 || !segs[0].StartedAt.Equal(t0) || segs[0].EndedAt == nil || !segs[0].EndedAt.Equal(t0.Add(7*time.Minute)) ||
		!segs[1].StartedAt.Equal(segment) || segs[1].EndedAt != nil {
		t.Errorf("各段起止：%+v", segs)
	}
	if own, err := s.IncidentSegments(ctx, "inc-1"); err != nil || !reflect.DeepEqual(own, d.Segments) || !reflect.DeepEqual(own, segs) {
		t.Errorf("别的事件的链上画它时读到的各段，与它自己详情里的同一份：%+v %v", own, err)
	}
	if none, err := s.IncidentSegments(ctx, "nope"); err != nil || none != nil {
		t.Errorf("没有的事件：%+v %v", none, err)
	}
	openIncidentFor(t, s, "inc-root", "shop/deployment/api", t0)
	s.ApplyLinks(ctx, []aiops.IncidentLink{{ClusterID: "c1", IncidentID: "inc-1", RootIncidentID: "inc-root", Path: []aiops.LinkPathStep{{EntityKey: podA}}, At: t0}})
	if _, impacted := s.IncidentLinks(ctx, "c1", "inc-root"); len(impacted) != 1 || impacted[0].Recurrence != 1 {
		t.Errorf("关联的摘要里带着它又坏过几次：%+v", impacted)
	}
}
