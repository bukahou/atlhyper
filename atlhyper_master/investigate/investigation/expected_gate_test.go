package investigation

import (
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

func planned(now time.Time) *aiops.ExpectedInterruption {
	return &aiops.ExpectedInterruption{Kind: aiops.ExpectedKindRollout, Label: "web", Until: now.Add(2 * time.Minute)}
}

// 计划内的中断从开立到关闭都不调模型、时间线只记一条；转成正常故障时按平时的规则查一次，之后的升档照常判
func TestExpected_InvestigatedOnceWhenOverdue(t *testing.T) {
	inc := casefiletest.MakeTestIncident()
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
