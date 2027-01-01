package investigation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

func planned(now time.Time) *aiops.ExpectedInterruption {
	return &aiops.ExpectedInterruption{Kind: aiops.ExpectedKindRollout, Label: "web", Until: now.Add(2 * time.Minute)}
}

// 计划内的中断从开立到关闭都不调模型、时间线只记一条；转成正常故障时按平时的规则查一次，之后的升档照常判
func TestExpected_InvestigatedOnceWhenOverdue(t *testing.T) {
	inc := makeTestIncident()
	bt, repo, svc, e := linkedTrigger(map[string]string{})
	bt.queue = make(chan triggerEvent, 16)
	e.bgTrigger = bt
	now := time.Now()
	send := func(kind aiops.TransitionKind, x *aiops.ExpectedInterruption) {
		e.OnIncidentTransition(aiops.IncidentTransition{Kind: kind, IncidentID: inc.ID, Severity: "critical", ToState: aiops.StateIncident, At: now, Expected: x})
		for len(bt.queue) > 0 {
			bt.processSync(<-bt.queue)
		}
	}
	for _, kind := range []aiops.TransitionKind{aiops.TransitionCreated, aiops.TransitionEscalated, aiops.TransitionSeverityRaised, aiops.TransitionRecurred} {
		send(kind, planned(now))
	}
	if svc.callCount.Load() != 0 {
		t.Fatalf("计划内的不自动调查（调了 %d 次）", svc.callCount.Load())
	}
	if len(repo.added) != 1 || repo.added[0].EventType != aiops.TimelineInvestigationSkipped {
		t.Fatalf("时间线只记一条：%+v", repo.added)
	}
	var d aiops.InvestigationSkip
	if err := json.Unmarshal([]byte(repo.added[0].Detail), &d); err != nil || d.Reason != aiops.InvestigationSkipExpected {
		t.Errorf("原因是计划内：%+v %v", d, err)
	}

	send(aiops.TransitionExpectedOverdue, nil)
	if got := svc.callCount.Load(); got != 1 {
		t.Errorf("转成正常故障查一次，调了 %d 次", got)
	}
}

// 主控重启后接着查：计划内的不补查；因为计划内而没查的那一条，不算「自动调查已经定过了」
func TestExpected_ResumeAfterRestart(t *testing.T) {
	skip := func(reason string) *database.AIOpsIncidentTimeline {
		raw, _ := json.Marshal(aiops.InvestigationSkip{Reason: reason})
		return &database.AIOpsIncidentTimeline{EventType: aiops.TimelineInvestigationSkipped, Detail: string(raw)}
	}
	if decidesAuto(skip(aiops.InvestigationSkipExpected)) || !decidesAuto(skip(aiops.InvestigationSkipLinked)) {
		t.Error("计划内那一条不算定过，别的原因算")
	}
}

// 给模型看的材料：以前出过的事件不含计划内的；同时段的照列、标明是计划内的中断
func TestExpected_InEvidence(t *testing.T) {
	inc := makeTestIncident()
	overdueAt := inc.StartedAt
	list := []*database.AIOpsIncident{
		{ID: "old-planned", ExpectedKind: aiops.ExpectedKindRollout, ExpectedLabel: "web"},
		{ID: "old-overdue", ExpectedKind: aiops.ExpectedKindRollout, ExpectedOverdueAt: &overdueAt},
		{ID: "old-normal"},
	}
	repo := &mockIncidentRepo{incident: inc, entities: makeTestEntities(), timeline: makeTestTimeline(), byEntity: list}
	e := NewEnricher(repo, &reportsByIncident{}, newMockAIService("{}"))
	ev, err := e.sources.assembleIncidentContext(context.Background(), inc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.historical) != 2 || ev.historical[0].ID != "old-overdue" || len(list) != 3 || list[0].ID != "old-planned" {
		t.Errorf("历史去掉计划内的、不动原来的列表：%d", len(ev.historical))
	}
	if got := concurrentLine(list[0]); !strings.Contains(got, "计划内的中断（正在发布 web），不是故障") {
		t.Errorf("同时段的标明：%s", got)
	}
	if got := concurrentLine(list[1]); strings.Contains(got, "计划内") {
		t.Errorf("转过的不标：%s", got)
	}
}
