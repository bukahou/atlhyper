package aiops

import (
	"testing"
	"time"
)

func TestIncidentWithoutOperators(t *testing.T) {
	at := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)
	src := &Incident{ID: "inc-1", Owner: &IncidentOwner{UserID: 7, Name: "alice", ClaimedAt: at}}
	got := src.WithoutOperators()
	if got.Owner == nil || got.Owner.Name != "" || got.Owner.UserID != 0 || !got.Owner.ClaimedAt.Equal(at) {
		t.Errorf("处理人应只留认领时间，得到 %+v", got.Owner)
	}
	if src.Owner.Name != "alice" {
		t.Error("不应改原对象（可能来自共享缓存）")
	}
	if (&Incident{ID: "inc-2"}).WithoutOperators().Owner != nil {
		t.Error("没人认领仍为 null")
	}
}

func TestIncidentDetailWithoutOperators(t *testing.T) {
	src := &IncidentDetail{
		Incident: Incident{ID: "inc-1", Owner: &IncidentOwner{UserID: 7, Name: "alice"}},
		Timeline: []*IncidentTimeline{
			{EventType: TimelineHandedOff, Detail: `{"actor":"alice","to":"bob","note":"交给你了"}`},
			{EventType: TimelineStateChange, Detail: "healthy -> warning"},
		},
		TimelineView: []IncidentTimelineItem{
			{Kind: TimelineItemHandedOff, Actor: "alice", Target: "bob", Note: "交给你了"},
			{Kind: TimelineItemClaimed, Actor: "alice"},
		},
	}
	got := src.WithoutOperators()
	if got.Owner.Name != "" {
		t.Error("详情的处理人也要去掉")
	}
	if got.Timeline[0].Detail != "" || got.Timeline[1].Detail != "healthy -> warning" {
		t.Errorf("只清认领 / 转交 / 放手那几条的原文，得到 %q %q", got.Timeline[0].Detail, got.Timeline[1].Detail)
	}
	for _, it := range got.TimelineView {
		if it.Actor != "" || it.Target != "" || it.Note != "" {
			t.Errorf("时间线不应带人名与留言：%+v", it)
		}
	}
	if src.TimelineView[0].Actor != "alice" || src.Timeline[0].Detail == "" || src.Owner.Name != "alice" {
		t.Error("不应改原对象")
	}
}

// 方案的几步：批准人去掉（原文一起清），方案本身（改什么、改哪个对象、结果）照给；按方案恢复只留份数
func TestIncidentDetailWithoutOperators_Plans(t *testing.T) {
	src := &IncidentDetail{
		Incident: Incident{ID: "inc-1", OwnerStatus: OwnerPlanRecovered, PlanRecovery: &IncidentPlanRecovery{Plans: 2, ApprovedBy: []string{"alice"}}},
		Timeline: []*IncidentTimeline{{EventType: TimelinePlanApproved, Detail: `{"planId":"p","change":"scale","actor":"alice"}`}},
		TimelineView: []IncidentTimelineItem{
			{Kind: TimelinePlanApproved, Actor: "alice", Plan: &IncidentTimelinePlan{ID: "p", Change: "scale", Namespace: "shop", Name: "api"}},
		},
	}
	got := src.WithoutOperators()
	if got.Timeline[0].Detail != "" || got.TimelineView[0].Actor != "" || got.TimelineView[0].Plan == nil || got.TimelineView[0].Plan.Name != "api" {
		t.Errorf("批准人去掉、方案照给：%q %+v", got.Timeline[0].Detail, got.TimelineView[0])
	}
	if got.PlanRecovery == nil || got.PlanRecovery.Plans != 2 || len(got.PlanRecovery.ApprovedBy) != 0 {
		t.Errorf("按方案恢复只留份数：%+v", got.PlanRecovery)
	}
	if len(src.PlanRecovery.ApprovedBy) != 1 || src.Timeline[0].Detail == "" {
		t.Error("不应改原对象")
	}
}

// 处理人是不是这次请求的人：按请求填进副本（不改原对象）；去掉操作人时这一项保留（只说「是不是你」，不带别人的名字）
func TestIncidentForViewer(t *testing.T) {
	src := &Incident{ID: "inc-1", Owner: &IncidentOwner{UserID: 7, Name: "alice"}}
	if got := src.ForViewer(7); got.Owner == nil || !got.Owner.Mine || got.Owner.Name != "alice" {
		t.Errorf("处理人是自己：%+v", got.Owner)
	}
	if got := src.ForViewer(8); got.Owner.Mine {
		t.Errorf("处理人是别人：%+v", got.Owner)
	}
	if src.Owner.Mine {
		t.Error("不应改原对象（可能来自共享缓存）")
	}
	if got := src.ForViewer(7).WithoutOperators(); !got.Owner.Mine || got.Owner.Name != "" {
		t.Errorf("去掉操作人后仍知道是不是自己：%+v", got.Owner)
	}
	if (&Incident{ID: "inc-2"}).ForViewer(7).Owner != nil {
		t.Error("没人认领仍为 null")
	}
	d := &IncidentDetail{Incident: *src}
	if got := d.ForViewer(7); !got.Owner.Mine || d.Owner.Mine {
		t.Errorf("详情：%+v（原对象 %+v）", got.Owner, d.Owner)
	}
}
