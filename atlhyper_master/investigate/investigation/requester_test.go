package investigation

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 深度分析与复盘起草替谁做：手动发起的是那个人；自动触发的是 AtlHyper 自己，按被授权的那一级记；
// 通道分开（分析 / 复盘），经由这起事件
func TestAnalysisActorSystemWhenAuto(t *testing.T) {
	newE := func(svc *recordingAIService) *Enricher {
		e := NewEnricher(casefile.Sources{IncidentRepo: &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}, ReportRepo: &casefiletest.HistoryReportRepo{}}, svc)
		e.sources.AnalysisLevel, e.sources.AnalysisAllow = 2, casefiletest.AllowAll
		return e
	}
	auto := &recordingAIService{mockAIService: newMockAIService(`{}`)}
	if err := newE(auto).runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerIncidentCreated}); err != nil {
		t.Fatal(err)
	}
	if got := auto.req; got.Channel != toolbase.ChannelAnalysis || got.Actor != toolbase.SystemActor(2) || got.Via != "incident:inc-test-001" {
		t.Errorf("自动触发：channel=%s actor=%+v via=%s", got.Channel, got.Actor, got.Via)
	}

	bob := toolbase.UserActor(5, "bob", 3)
	manual := &recordingAIService{mockAIService: newMockAIService(`{}`)}
	if err := newE(manual).runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerManual, RequestedBy: "bob", Requester: &bob}); err != nil {
		t.Fatal(err)
	}
	if manual.req.Actor != bob {
		t.Errorf("手动发起：%+v", manual.req.Actor)
	}

	for name, by := range map[string]*toolbase.Actor{"自动起草": nil, "手动起草": &bob} {
		svc := &recordingPostmortemAI{mockAIService: newMockAIService("")}
		e := NewEnricher(casefile.Sources{IncidentRepo: casefiletest.SandboxIncident(), ReportRepo: &casefiletest.HistoryReportRepo{}}, svc)
		e.sources.AnalysisLevel, e.sources.AnalysisAllow = 2, casefiletest.AllowAll
		if _, err := e.DraftPostmortem(context.Background(), "inc-1", model.PostmortemTimes{}, by); err != nil {
			t.Fatal(err)
		}
		want := toolbase.SystemActor(2)
		if by != nil {
			want = *by
		}
		if svc.req.Channel != toolbase.ChannelPostmortem || svc.req.Actor != want || svc.req.Via != "incident:inc-1" {
			t.Errorf("%s：channel=%s actor=%+v via=%s", name, svc.req.Channel, svc.req.Actor, svc.req.Via)
		}
	}
}
