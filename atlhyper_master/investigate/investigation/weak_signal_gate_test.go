package investigation

import (
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 开立时只有一个弱信号：开立这次不调模型，时间线记一条 weak_signal（再来一次开立也只记一条）；之后的升级照常查
func TestBackgroundTrigger_WeakOpeningNotInvestigated(t *testing.T) {
	inc := casefiletest.MakeTestIncident()
	bt, repo, svc, _ := linkedTrigger(map[string]string{})

	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "medium", Trigger: aiops.TriggerIncidentCreated, WeakOpening: true})
	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "medium", Trigger: aiops.TriggerIncidentCreated, WeakOpening: true})
	if svc.callCount.Load() != 0 {
		t.Fatalf("开立时只有一个弱信号不自动调查（调了 %d 次）", svc.callCount.Load())
	}
	if len(repo.added) != 1 || repo.added[0].EventType != aiops.TimelineInvestigationSkipped {
		t.Fatalf("时间线只记一条：%+v", repo.added)
	}
	var d aiops.InvestigationSkip
	if err := json.Unmarshal([]byte(repo.added[0].Detail), &d); err != nil || d.Reason != aiops.InvestigationSkipWeakSignal {
		t.Errorf("weak_signal：%+v %v", d, err)
	}
	if got := casefile.TimelineText(repo.added[0]); got != "开立时只有一个弱信号（低流量服务的一次失败这一类），开立时没有自动调查；升级时照常自动调查" {
		t.Errorf("给模型的时间线：%q", got)
	}
	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "high", Trigger: aiops.TriggerStateEscalated})
	if svc.callCount.Load() != 1 {
		t.Errorf("升级时照常查（调了 %d 次）", svc.callCount.Load())
	}
}

// 对照：开立时不是只有一个弱信号的（硬信号、两个信号，引擎不标）照常查
func TestBackgroundTrigger_NotWeakOpeningInvestigated(t *testing.T) {
	inc := casefiletest.MakeTestIncident()
	bt, repo, svc, _ := linkedTrigger(map[string]string{})
	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "medium", Trigger: aiops.TriggerIncidentCreated})
	if svc.callCount.Load() != 1 || len(repo.added) != 0 {
		t.Errorf("照常查：调了 %d 次、时间线 %d 条", svc.callCount.Load(), len(repo.added))
	}
}

// 引擎发来的建事件带着 WeakOpening：交进队列的触发也带着（别的变化不带）
func TestOnIncidentTransition_CarriesWeakOpening(t *testing.T) {
	e := NewEnricher(casefile.Sources{IncidentRepo: &casefiletest.MockIncidentRepo{}, ReportRepo: &casefiletest.ReportsByIncident{}}, newMockAIService("{}"))
	bt := &backgroundTrigger{enricher: e, queue: make(chan triggerEvent, 4)}
	e.bgTrigger = bt
	e.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: "inc-1", Severity: "medium", WeakOpening: true})
	e.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionEscalated, IncidentID: "inc-1", Severity: "high"})
	if got := <-bt.queue; got.Trigger != aiops.TriggerIncidentCreated || !got.WeakOpening {
		t.Errorf("建事件：%+v", got)
	}
	if got := <-bt.queue; got.Trigger != aiops.TriggerStateEscalated || got.WeakOpening {
		t.Errorf("升级：%+v", got)
	}
}
