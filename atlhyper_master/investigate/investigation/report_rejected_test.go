package investigation

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
)

// rejectingAIService 交报告一直被退回：分析结束时没收下报告，结果里带退回了几次与最后一次的各处
type rejectingAIService struct {
	*mockAIService
	rejections int
	issues     []toolkit.ParamIssue
}

func (s *rejectingAIService) Analyze(context.Context, *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	end := ai.EndNoReport
	if s.rejections > 0 {
		end = ai.EndReportRejected
	}
	return &ai.AnalyzeResult{End: end, ProviderName: "p", Model: "m", ToolCalls: 13, ReportRejections: s.rejections, LastReportIssues: s.issues}, nil
}

// 交了报告但都被退回：失败的错误码是 ai_report_rejected；状态里记退回了几次、最后一次哪几栏不合格（去重、按出现的先后）
func TestRunAnalysis_RejectedReportFailsWithItsOwnCode(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
	reports := &casefiletest.CaptureReportRepo{}
	svc := &rejectingAIService{mockAIService: newMockAIService(`{}`), rejections: 6, issues: []toolkit.ParamIssue{
		{Field: "proposals[0].change.limits.memory", Category: toolkit.IssueInvalidValue, Section: report.SectionChange},
		{Field: "confirmed[0].basis", Category: toolkit.IssueEmpty, Section: report.SectionConfirmed},
		{Field: "proposals[0].change.container", Category: toolkit.IssueInvalidValue, Section: report.SectionChange},
		{Category: toolkit.IssueSchema},
	}}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: reports}, svc)
	req := AnalysisRequest{IncidentID: "inc-test-001", Trigger: "manual"}
	err := e.runAnalysis(context.Background(), req)
	if ai.ErrorCode(err) != ai.CodeReportRejected || len(reports.Saved) != 0 {
		t.Fatalf("错误码 %s（%v），存下 %d 份", ai.ErrorCode(err), err, len(reports.Saved))
	}

	jobs := newAnalysisJobs(time.Now)
	jobs.start(req, 0)
	jobs.finish(req.IncidentID, err)
	job, _ := jobs.get(req.IncidentID)
	if job.ErrorCode != ai.CodeReportRejected || job.ReportRejections != 6 ||
		!reflect.DeepEqual(job.RejectedParts, []string{report.SectionChange, report.SectionConfirmed, report.SectionStructure}) {
		t.Errorf("状态：%+v", job)
	}

	// 模型没调交报告的工具：照旧 ai_no_report，不带退回
	svc.rejections, svc.issues = 0, nil
	err = e.runAnalysis(context.Background(), req)
	if ai.ErrorCode(err) != ai.CodeNoReport || errors.Is(err, ai.ErrReportRejected) {
		t.Errorf("没交：%s（%v）", ai.ErrorCode(err), err)
	}
	jobs.start(AnalysisRequest{IncidentID: "inc-2"}, 0)
	jobs.finish("inc-2", err)
	if job, _ := jobs.get("inc-2"); job.ReportRejections != 0 || job.RejectedParts != nil {
		t.Errorf("没交时不带退回：%+v", job)
	}
}
