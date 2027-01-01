package investigation

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// linkedTrigger 一起事件与后台触发器；active 是现在归在哪个源头下（引擎这一轮的归并结果）
func linkedTrigger(active map[string]string) (*backgroundTrigger, *timelineRepo, *mockAIService, *Enricher) {
	inc := casefiletest.MakeTestIncident()
	repo := &timelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: inc, Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}}
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &casefiletest.ReportsByIncident{}}, svc)
	e.SetLinks(casefiletest.FakeLinks{Active: active})
	return &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}, repo, svc, e
}

// 归到源头下的一起：开立、升级都不自动调查，时间线只记一条（reason = linked，带源头的事件号），给模型的时间线写「调查与复盘见源头」
func TestBackgroundTrigger_LinkedMemberSkipped(t *testing.T) {
	inc := casefiletest.MakeTestIncident()
	bt, repo, svc, _ := linkedTrigger(map[string]string{inc.ID: "inc-root"})

	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "critical", Trigger: aiops.TriggerStateEscalated})
	if svc.callCount.Load() != 0 {
		t.Fatalf("归到源头下的不自动调查（调了 %d 次）", svc.callCount.Load())
	}
	if len(repo.added) != 1 || repo.added[0].EventType != aiops.TimelineInvestigationSkipped {
		t.Fatalf("时间线只记一条：%+v", repo.added)
	}
	var d aiops.InvestigationSkip
	if err := json.Unmarshal([]byte(repo.added[0].Detail), &d); err != nil || d.Reason != aiops.InvestigationSkipLinked || d.RootIncidentID != "inc-root" {
		t.Errorf("linked，带源头：%+v %v", d, err)
	}
	if got := casefile.TimelineText(repo.added[0]); got != "这一起按依赖路径归到源头 inc-root 下，没有另外自动调查：调查与复盘见源头" {
		t.Errorf("给模型的时间线：%q", got)
	}
}

// 对照：没归到源头下的照常查；挂上之前已经开始的调查照查完，挂上之后才到的触发才挡下
func TestBackgroundTrigger_LinkedAfterStartKeepsRunningInvestigation(t *testing.T) {
	inc := casefiletest.MakeTestIncident()
	active := map[string]string{}
	bt, repo, svc, _ := linkedTrigger(active)

	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	if svc.callCount.Load() != 1 || len(repo.added) != 0 {
		t.Fatalf("没归到源头下的照常查：调了 %d 次、时间线 %d 条", svc.callCount.Load(), len(repo.added))
	}
	active[inc.ID] = "inc-root" // 这时才挂到源头下
	bt.processSync(triggerEvent{IncidentID: inc.ID, Severity: "critical", Trigger: aiops.TriggerStateEscalated})
	if svc.callCount.Load() != 1 {
		t.Errorf("挂上之后到的升级不再查（调了 %d 次）", svc.callCount.Load())
	}
	if len(repo.added) != 1 {
		t.Errorf("挂上之后的触发记一条：%+v", repo.added)
	}
}

// 人点的调查不受限：归到源头下的一起照样能手动深度分析
func TestManualAnalysisOnLinkedMember(t *testing.T) {
	inc := casefiletest.MakeTestIncident()
	svc := &recordingAIService{mockAIService: newMockAIService(`{}`)}
	e := NewEnricher(casefile.Sources{IncidentRepo: &casefiletest.MockIncidentRepo{Incident: inc, Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}, ReportRepo: &casefiletest.HistoryReportRepo{}}, svc)
	e.sources.AnalysisLevel, e.sources.AnalysisAllow = 2, casefiletest.AllowAll
	e.SetLinks(casefiletest.FakeLinks{Active: map[string]string{inc.ID: "inc-root"}})
	bob := toolbase.UserActor(5, "bob", 3)
	if err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: inc.ID, Trigger: aiops.TriggerManual, RequestedBy: "bob", Requester: &bob}); err != nil {
		t.Fatal(err)
	}
	if svc.req == nil {
		t.Error("人点的深度分析应照常调模型")
	}
}

// 一组的代表归到了源头下：组员加入不为它重查
func TestRegroupSkippedWhenRepresentativeLinked(t *testing.T) {
	at := time.Now().UTC()
	repo := &timelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: casefiletest.ProbeIncident("inc-a", "a.example.com", at), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}}
	reports := &casefiletest.ReportsByIncident{Runs: map[string][]*database.AIReport{"inc-a": {{IncidentID: "inc-a", Role: "analysis", Trigger: aiops.TriggerIncidentCreated, CreatedAt: at}}}}
	svc := newMockAIService(`{}`)
	run := func(active map[string]string) *Enricher {
		e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: reports}, svc)
		e.bgTrigger = &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}
		e.SetLinks(casefiletest.FakeLinks{Active: active})
		e.reinvestigateOnRegroup("inc-a")
		return e
	}
	if e := run(map[string]string{"inc-a": "inc-root"}); svc.callCount.Load() != 0 || !e.regroup.claim("inc-a") {
		t.Errorf("代表归到源头下：不重查、也不占这一组的那一次（调了 %d 次）", svc.callCount.Load())
	}
	// 阳性对照：没归到源头下的代表照常走重查（占掉这一组的那一次）
	if e := run(nil); e.regroup.claim("inc-a") {
		t.Error("没归到源头下的代表应照常走重查")
	}
}
