package investigation

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// historyReportRepo 已有一份上一次的深度分析报告；新存的报告记下并给编号
type historyReportRepo struct {
	captureReportRepo
	earlier []*database.AIReport
}

func (h *historyReportRepo) Create(ctx context.Context, r *database.AIReport) error {
	r.ID = 100 + int64(len(h.saved))
	return h.captureReportRepo.Create(ctx, r)
}

func (h *historyReportRepo) ListByIncident(context.Context, string) ([]*database.AIReport, error) {
	return h.earlier, nil
}

// recordingAIService 记下发给 Analyze 的请求，并像真的模型一样交一份
type recordingAIService struct {
	*mockAIService
	req *ai.AnalyzeRequest
}

func (r *recordingAIService) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	r.req = req
	if _, err := req.Finish.Call(ctx, req.ClusterID, allowAll, []byte(reporttest.GoodReport)); err != nil {
		return nil, err
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
}

type recordingPlanSink struct {
	proposed    []int64
	forApproval []int64
	superseded  []string
}

func (s *recordingPlanSink) ProposeForApproval(_ context.Context, _, _ string, reportID int64, _ []model.InvestigationProposal) error {
	s.forApproval = append(s.forApproval, reportID)
	return nil
}

func (s *recordingPlanSink) ProposeFromReport(_ context.Context, _, _ string, reportID int64, _ []model.InvestigationProposal) error {
	s.proposed = append(s.proposed, reportID)
	return nil
}

func (s *recordingPlanSink) CheckTarget(string, model.PlanChange) (model.ChangeTargetCheck, error) {
	return model.ChangeTargetCheck{Skipped: model.TargetCheckNoSnapshot}, nil
}

func (s *recordingPlanSink) SupersedeProposals(_ context.Context, clusterID, incidentID string, reportID int64) error {
	s.superseded = append(s.superseded, clusterID+"|"+incidentID+"|"+string(rune('0'+reportID-100)))
	return nil
}

const earlierFindings = `{"failureExtent": "none", "summary":"Pod 反复被内存超限终止","rootCause":{"statement":"内存上限 16Mi 不够"},"confirmed":[],"ruledOut":[],` +
	`"open":[{"statement":"定时占内存的命令像是故意的","basis":"启动 20 秒后每 30 秒执行一次","key":"timed-memory-command"}],"confidence":0.88}`

// 补充说明后重新调查：说明与上一次的结论只进这一次发给模型的用户消息，系统提示词逐字不变；报告记下谁、带了什么说明；
// 存下后作废更早报告的待批准方案，再按新报告建方案
func TestAnalysis_NoteOnlyInUserMessage(t *testing.T) {
	repo := &mockIncidentRepo{incident: makeTestIncident(), entities: makeTestEntities(), timeline: makeTestTimeline()}
	reports := &historyReportRepo{earlier: []*database.AIReport{
		{ID: 41, IncidentID: "inc-test-001", Role: "background", Summary: "后台摘要", CreatedAt: time.Now()},
		{ID: 40, IncidentID: "inc-test-001", Role: "analysis", Findings: earlierFindings, Proposals: "[]", CreatedAt: time.Date(2026, 12, 4, 11, 47, 0, 0, time.UTC)},
	}}
	svc := &recordingAIService{mockAIService: newMockAIService(`{}`)}
	sink := &recordingPlanSink{}
	e := NewEnricher(repo, reports, svc)
	e.SetPlanSink(sink)
	note := "这是测试对象，dd 是故意的，请按调大内存上限给方案"

	if err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerManual, RequestedBy: "alice", Note: note}); err != nil {
		t.Fatal(err)
	}
	if svc.req.System(nil) != prompts.BuildAnalysisPrompt(ai.MaxToolCallsPerRound, report.ReportName, codeReading(true), nil) {
		t.Error("系统提示词不能因为说明而变")
	}
	for _, want := range []string{note, "alice", "内存上限 16Mi 不够", "88%", "定时占内存的命令像是故意的", "没有给出能直接执行的改动"} {
		if !strings.Contains(svc.req.UserPrompt, want) {
			t.Errorf("用户消息缺「%s」：\n%s", want, svc.req.UserPrompt)
		}
	}
	if strings.Contains(svc.req.UserPrompt, "## 同一件事上一次查到哪了") {
		t.Error("带说明时上一次的结论只写在说明那一段，不写两遍")
	}
	if len(reports.saved) != 1 || reports.saved[0].RequestedBy != "alice" || reports.saved[0].Note != note || reports.saved[0].Trigger != aiops.TriggerManual {
		t.Fatalf("报告应记下谁与说明：%+v", reports.saved)
	}
	if len(sink.superseded) != 1 || sink.superseded[0] != "cluster-1|inc-test-001|0" || len(sink.proposed) != 1 || sink.proposed[0] != 100 {
		t.Errorf("先作废更早的、再按新报告建：superseded=%v proposed=%v", sink.superseded, sink.proposed)
	}

	// 不带说明：没有说明那一段；早先那次查到哪了写在「同一件事」一节，写明按几点的情况、不当成这一次的原因
	svc.req = nil
	if err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerAutoEscalation}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(svc.req.UserPrompt, "补充的说明") || strings.Contains(svc.req.UserPrompt, "上一次调查的结论（") {
		t.Errorf("不带说明时不加那两段：\n%s", svc.req.UserPrompt)
	}
	for _, want := range []string{"## 同一件事上一次查到哪了", "这起事件早先查过一次（按 ", "内存上限 16Mi 不够", "定时占内存的命令像是故意的", "不当成这一次的原因"} {
		if !strings.Contains(svc.req.UserPrompt, want) {
			t.Errorf("缺「%s」：\n%s", want, svc.req.UserPrompt)
		}
	}
}

// 进行中的状态带着谁发起、带了什么说明
func TestAnalysisJob_CarriesRequesterAndNote(t *testing.T) {
	jobs := newAnalysisJobs(time.Now)
	if jobs.start(AnalysisRequest{IncidentID: "inc-1", RequestedBy: "alice", Note: "说明"}, 0) == nil {
		t.Fatal("应启动")
	}
	if j, _ := jobs.get("inc-1"); j.RequestedBy != "alice" || j.Note != "说明" {
		t.Errorf("进行中的状态：%+v", j)
	}
	if jobs.start(AnalysisRequest{IncidentID: "inc-1", Note: "再点一次"}, 0) != nil {
		t.Error("正在查时不再起")
	}
}

func (h *historyReportRepo) CreateIfIncident(ctx context.Context, rep *database.AIReport, _ database.IncidentMark) (bool, error) {
	return true, h.Create(ctx, rep)
}
