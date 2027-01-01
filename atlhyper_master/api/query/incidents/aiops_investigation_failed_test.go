package incidents

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 失败的调查照样给出这一次的各步：交报告那一步带交上去的改动（原样 JSON）与退回的各处；带退回了几次、最后一次哪几栏不合格
func TestGetIncidentInvestigation_FailedShowsStepsAndRejections(t *testing.T) {
	submitted := `{"summary":"正文不该出现在改动里","rootCause":{"statement":"上限太小"},"confirmed":[],"ruledOut":[],"open":[],"confidence":0.9,
		"proposals":[{"title":"先看看","rationale":"r"},{"title":"调大上限","rationale":"r","change":{"kind":"set_resources","target":{"kind":"Deployment","namespace":"shop-dev","name":"plan-sandbox"},"container":"web","limits":{"memory":"64MiB"}}}]}`
	job := investigation.AnalysisJob{IncidentID: "inc-1", State: investigation.JobFailed, ErrorCode: ai.CodeReportRejected, StartedAt: time.Date(2026, 12, 4, 13, 21, 0, 0, time.UTC),
		RequestedBy: "bob", Note: "dd 是故意的", ReportRejections: 6, RejectedParts: []string{report.SectionChange},
		Steps: []ai.AnalyzeStep{
			{Round: 1, ToolCalls: []ai.ToolCallRecord{{Tool: "get_events", Params: `{"namespace":"shop-dev","name":"plan-sandbox"}`, ResultSummary: "OOMKilled"}}},
			{Round: 7, ToolCalls: []ai.ToolCallRecord{{Tool: report.ReportName, Params: submitted, ResultSummary: "执行失败: 参数不合法：…",
				Issues: []toolkit.ParamIssue{{Field: "proposals[1].change.limits.memory", Category: toolkit.IssueInvalidValue, Section: report.SectionChange, Value: "64MiB",
					Detail: `写成 "64MiB"，不是 K8s 的数量写法；K8s 的写法是 64Mi`}}}}},
		}}
	failed := &aiops.InvestigationFailedDetail{InvestigationFailure: aiops.InvestigationFailure{Role: aiops.InvestigationRoleAnalysis, Trigger: investigation.TriggerManual,
		ErrorCode: ai.CodeReportRejected, StartedAt: job.StartedAt, ReportRejections: 6, RejectedParts: []string{report.SectionChange}}, RequestedBy: "bob", Note: "dd 是故意的"}
	q := &AIOpsQuery{aiopsAI: runningAnalyzer{job: job, failed: failed}}
	got, err := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationFailed || got.ErrorCode != ai.CodeReportRejected || got.ReportRejections != 6 ||
		!reflect.DeepEqual(got.RejectedParts, []string{"change"}) || got.RequestedBy != "bob" {
		t.Fatalf("失败的这一次：%+v", got)
	}
	if len(got.Steps) != 2 {
		t.Fatalf("各步：%+v", got.Steps)
	}
	if s := got.Steps[0]; s.Changes == nil || len(s.Changes) != 0 || s.Rejections == nil || len(s.Rejections) != 0 {
		t.Errorf("别的步给空数组：%+v", s)
	}
	s := got.Steps[1]
	if len(s.Changes) != 1 || s.Changes[0].Proposal != 1 || !strings.Contains(s.Changes[0].Change, `"memory":"64MiB"`) || strings.Contains(s.Changes[0].Change, "正文") {
		t.Errorf("交上去的改动：%+v", s.Changes)
	}
	if len(s.Rejections) != 1 || s.Rejections[0].Field != "proposals[1].change.limits.memory" || !strings.Contains(s.Rejections[0].Detail, "64Mi") {
		t.Errorf("退回的各处：%+v", s.Rejections)
	}

	// 别的原因失败：不带退回
	q.aiopsAI = runningAnalyzer{job: investigation.AnalysisJob{IncidentID: "inc-1", State: investigation.JobFailed, ErrorCode: ai.CodeTimeout, StartedAt: job.StartedAt},
		failed: &aiops.InvestigationFailedDetail{InvestigationFailure: aiops.InvestigationFailure{Role: aiops.InvestigationRoleAnalysis, ErrorCode: ai.CodeTimeout,
			StartedAt: job.StartedAt, RejectedParts: []string{}}}}
	got, err = q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms)
	if err != nil || got.ReportRejections != 0 || got.RejectedParts == nil || len(got.RejectedParts) != 0 || got.Steps == nil {
		t.Errorf("超时失败：%+v（%v）", got, err)
	}
}
