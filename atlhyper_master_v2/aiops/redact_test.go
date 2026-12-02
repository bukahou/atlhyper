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
