package investigation

import (
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// fixedHolds 归组规则给的结果（按事件号）
type fixedHolds map[string]aiops.CoGroupHold

func (h fixedHolds) CoGroupHold(id string) aiops.CoGroupHold { return h[id] }

// 一组只自动调查代表那一起：其余的不调模型，时间线记一条 grouped（带代表的事件号与组里几起）
func TestBackgroundTrigger_GroupedMemberSkipped(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	member := casefiletest.ProbeIncident("inc-b", "b.example.com", now)
	repo := &timelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: member, Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline(),
		CoGroup: []*database.AIOpsIncident{casefiletest.ProbeIncident("inc-a", "a.example.com", now), member, casefiletest.ProbeIncident("inc-c", "c.example.com", now)}}}
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &casefiletest.ReportsByIncident{}}, svc)
	e.SetCoGroups(fixedHolds{"inc-b": {GroupID: "inc-a"}})
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}

	bt.processSync(triggerEvent{IncidentID: "inc-b", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	bt.processSync(triggerEvent{IncidentID: "inc-b", Severity: "high", Trigger: aiops.TriggerStateEscalated})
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
	if got := casefile.TimelineText(repo.added[0]); got != "这一起与另外 2 起同一时刻由同一条检测触发，归成一组，只自动调查代表那一起（inc-a）" {
		t.Errorf("给模型的时间线：%q", got)
	}
}

// 代表照常走原来的上限：被按对象的每天上限挡住就跳过（⛔ 不换一起来查），组里其余的也不查 —— 全组都没自动调查
func TestBackgroundTrigger_RepresentativeCappedNobodyInvestigated(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	rep := casefiletest.ProbeIncident("inc-a", "a.example.com", now)
	old := func(id string) *database.AIOpsIncident {
		o := casefiletest.ProbeIncident(id, "a.example.com", now.Add(-5*time.Hour))
		o.State, o.CoGroupID = "stable", ""
		return o
	}
	repo := &timelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: rep, Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline(),
		ByEntity: []*database.AIOpsIncident{rep, old("inc-x"), old("inc-y")}}}
	reports := &casefiletest.ReportsByIncident{Runs: map[string][]*database.AIReport{
		"inc-x": {autoReport("inc-x", aiops.TriggerIncidentCreated, now.Add(-5*time.Hour)), autoReport("inc-x", aiops.TriggerStateEscalated, now.Add(-4*time.Hour))},
		"inc-y": {autoReport("inc-y", aiops.TriggerIncidentCreated, now.Add(-3*time.Hour))},
	}}
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: reports}, svc)
	e.SetCoGroups(fixedHolds{"inc-a": {GroupID: "inc-a", Representative: true}, "inc-b": {GroupID: "inc-a"}})
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}

	bt.processSync(triggerEvent{IncidentID: "inc-a", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	bt.processSync(triggerEvent{IncidentID: "inc-b", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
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
	repo := &timelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: casefiletest.ProbeIncident("inc-a", "a.example.com", now), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}}
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &casefiletest.ReportsByIncident{}}, svc)
	e.SetCoGroups(fixedHolds{"inc-a": {Until: now.Add(50 * time.Millisecond), GroupID: "inc-a", Representative: true}})
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}, queue: make(chan triggerEvent, 4)}

	bt.processSync(triggerEvent{IncidentID: "inc-a", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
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
