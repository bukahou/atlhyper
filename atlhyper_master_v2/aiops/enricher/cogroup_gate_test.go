package enricher

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// fixedHolds 归组规则给的结果（按事件号）
type fixedHolds map[string]aiops.CoGroupHold

func (h fixedHolds) CoGroupHold(id string) aiops.CoGroupHold { return h[id] }

func probeIncident(id, host string, at time.Time) *database.AIOpsIncident {
	return &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "incident", Severity: "high", Subject: "_cluster/host/" + host,
		Source: database.IncidentSourceDetector, DetectorKey: string(model.DetectorProbeUnreachable), DetectorTarget: host,
		StartedAt: at, CreatedAt: at, CoGroupID: "inc-a"}
}

// 一组只自动调查代表那一起：其余的不调模型，时间线记一条 grouped（带代表的事件号与组里几起）
func TestBackgroundTrigger_GroupedMemberSkipped(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	member := probeIncident("inc-b", "b.example.com", now)
	repo := &timelineRepo{mockIncidentRepo: mockIncidentRepo{incident: member, entities: makeTestEntities(), timeline: makeTestTimeline(),
		coGroup: []*database.AIOpsIncident{probeIncident("inc-a", "a.example.com", now), member, probeIncident("inc-c", "c.example.com", now)}}}
	svc := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	e := NewEnricher(repo, &reportsByIncident{}, svc)
	e.SetCoGroups(fixedHolds{"inc-b": {GroupID: "inc-a"}})
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}

	bt.processSync(triggerEvent{IncidentID: "inc-b", Severity: "high", Trigger: TriggerIncidentCreated})
	bt.processSync(triggerEvent{IncidentID: "inc-b", Severity: "high", Trigger: TriggerStateEscalated})
	if svc.callCount.Load() != 0 {
		t.Fatalf("组里不是代表的不自动调查（调了 %d 次）", svc.callCount.Load())
	}
	if len(repo.added) != 1 || repo.added[0].EventType != aiops.TimelineInvestigationSkipped {
		t.Fatalf("时间线记一条：%+v", repo.added)
	}
	var d aiops.InvestigationSkip
	if err := json.Unmarshal([]byte(repo.added[0].Detail), &d); err != nil || d.Reason != aiops.InvestigationSkipGrouped || d.GroupIncidentID != "inc-a" || d.GroupSize != 3 {
		t.Errorf("grouped，调查见代表：%+v %v", d, err)
	}
	if got := timelineText(repo.added[0]); got != "这一起与另外 2 起同一时刻由同一条检测触发，归成一组，只自动调查代表那一起（inc-a）" {
		t.Errorf("给模型的时间线：%q", got)
	}
}

// 代表照常走原来的上限：被按对象的每天上限挡住就跳过（⛔ 不换一起来查），组里其余的也不查 —— 全组都没自动调查
func TestBackgroundTrigger_RepresentativeCappedNobodyInvestigated(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	rep := probeIncident("inc-a", "a.example.com", now)
	old := func(id string) *database.AIOpsIncident {
		o := probeIncident(id, "a.example.com", now.Add(-5*time.Hour))
		o.State, o.CoGroupID = "stable", ""
		return o
	}
	repo := &timelineRepo{mockIncidentRepo: mockIncidentRepo{incident: rep, entities: makeTestEntities(), timeline: makeTestTimeline(),
		byEntity: []*database.AIOpsIncident{rep, old("inc-x"), old("inc-y")}}}
	reports := &reportsByIncident{runs: map[string][]*database.AIReport{
		"inc-x": {autoReport("inc-x", TriggerIncidentCreated, now.Add(-5*time.Hour)), autoReport("inc-x", TriggerStateEscalated, now.Add(-4*time.Hour))},
		"inc-y": {autoReport("inc-y", TriggerIncidentCreated, now.Add(-3*time.Hour))},
	}}
	svc := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	e := NewEnricher(repo, reports, svc)
	e.SetCoGroups(fixedHolds{"inc-a": {GroupID: "inc-a", Representative: true}, "inc-b": {GroupID: "inc-a"}})
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}

	bt.processSync(triggerEvent{IncidentID: "inc-a", Severity: "high", Trigger: TriggerIncidentCreated})
	bt.processSync(triggerEvent{IncidentID: "inc-b", Severity: "high", Trigger: TriggerIncidentCreated})
	if svc.callCount.Load() != 0 {
		t.Fatalf("代表被上限挡住，组里其余的也不查（调了 %d 次）", svc.callCount.Load())
	}
	reasons := []string{}
	for _, row := range repo.added {
		var d aiops.InvestigationSkip
		_ = json.Unmarshal([]byte(row.Detail), &d)
		reasons = append(reasons, d.Reason)
	}
	if len(reasons) != 2 || reasons[0] != aiops.InvestigationSkipDailyCap || reasons[1] != aiops.InvestigationSkipGrouped {
		t.Errorf("代表记上限、其余记 grouped：%v", reasons)
	}
}

// 还说不准的（代表等窗口结束、还没归组的等一会儿）：先不查、也不算「已触发」，到点再交回队列
func TestBackgroundTrigger_HoldResubmits(t *testing.T) {
	now := time.Now().UTC()
	repo := &timelineRepo{mockIncidentRepo: mockIncidentRepo{incident: probeIncident("inc-a", "a.example.com", now), entities: makeTestEntities(), timeline: makeTestTimeline()}}
	svc := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	e := NewEnricher(repo, &reportsByIncident{}, svc)
	e.SetCoGroups(fixedHolds{"inc-a": {Until: now.Add(50 * time.Millisecond), GroupID: "inc-a", Representative: true}})
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}, queue: make(chan triggerEvent, 4)}

	bt.processSync(triggerEvent{IncidentID: "inc-a", Severity: "high", Trigger: TriggerIncidentCreated})
	if svc.callCount.Load() != 0 || len(bt.seen) != 0 {
		t.Fatalf("还在等：不查、不记已触发（调了 %d 次）", svc.callCount.Load())
	}
	select {
	case evt := <-bt.queue:
		if evt.IncidentID != "inc-a" {
			t.Errorf("到点交回的：%+v", evt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("到点没有交回队列")
	}
}

// 代表的调查上下文：写明同一时刻这条检测在这几个对象上一起触发（对象与各自的检测目标），探测从集群里的 Agent 发出，让它找共同的原因
func TestDescribeCoGroup(t *testing.T) {
	at := time.Date(2026, 12, 7, 13, 10, 14, 0, time.UTC)
	rows := []*database.AIOpsIncident{probeIncident("inc-a", "a.example.com", at), probeIncident("inc-b", "b.example.com", at), probeIncident("inc-c", "c.example.com", at.Add(40*time.Second))}
	got := describeCoGroup(rows[0], rows, "")
	for _, want := range []string{"3 起", "从外面打不开", "a.example.com", "b.example.com", "c.example.com", "集群里的 Station", "共同的原因", "这一起是代表"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺「%s」：\n%s", want, got)
		}
	}
	if describeCoGroup(rows[0], nil, "") != "" {
		t.Error("不在组里：没有这一节")
	}
	member := describeCoGroup(rows[1], rows, "")
	if !strings.Contains(member, "代表是 inc-a") {
		t.Errorf("组员：写明代表是哪一起：\n%s", member)
	}
	_ = context.Background
}
