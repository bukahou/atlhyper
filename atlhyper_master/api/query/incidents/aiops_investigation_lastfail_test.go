package incidents

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 有过结论之后再查没查完（预算用完、模型出错、超时）：上一份结论仍是当前那份（不挪进以前的调查），
// 失败另给 lastFailure（错误码、什么时候、谁、带的补充说明）；从没查出过结论的照旧是 failed
func TestGetIncidentInvestigation_FailedRerunKeepsConclusion(t *testing.T) {
	at := time.Date(2026, 12, 7, 13, 30, 0, 0, time.UTC)
	list := []*database.AIReport{
		{ID: 43, Role: "analysis", Trigger: "manual", RequestedBy: "alice", Note: "先看入口", CreatedAt: at,
			Findings: `{"summary":"s","rootCause":{"statement":"隧道断了"},"confirmed":[],"ruledOut":[],"open":[],"confidence":0.8}`, Proposals: "[]"},
		{ID: 41, Role: "analysis", Trigger: "auto_escalation", CreatedAt: at.Add(-time.Hour), RootCauseAnalysis: "更早的结论"},
	}
	failed := &aiops.InvestigationFailedDetail{InvestigationFailure: aiops.InvestigationFailure{Role: aiops.InvestigationRoleAnalysis, Trigger: investigation.TriggerManual,
		ErrorCode: ai.CodeBudgetExhausted, StartedAt: at.Add(2 * time.Hour), RejectedParts: []string{}}, RequestedBy: "bob", Note: "看一下 DNS"}
	q := &AIOpsQuery{aiReportRepo: reportsOf{list: list}, aiopsAI: runningAnalyzer{failed: failed}}
	got, err := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationDone || got.ReportID != 43 || got.Findings.RootCause.Statement != "隧道断了" || got.Note != "先看入口" {
		t.Fatalf("上一份结论仍是当前那份：%+v", got)
	}
	if len(got.History) != 1 || got.History[0].ReportID != 41 {
		t.Errorf("以前的调查不含当前那份：%+v", got.History)
	}
	f := got.LastFailure
	if f == nil || f.ErrorCode != ai.CodeBudgetExhausted || f.StartedAt != "2026-12-07T15:30:00Z" || f.RequestedBy != "bob" || f.Note != "看一下 DNS" || f.RejectedParts == nil {
		t.Fatalf("最近一次没查完：%+v", f)
	}

	// 失败早于当前结论（之后又查成了一次）：不提
	q.aiopsAI = runningAnalyzer{failed: &aiops.InvestigationFailedDetail{InvestigationFailure: aiops.InvestigationFailure{Role: aiops.InvestigationRoleAnalysis,
		ErrorCode: ai.CodeTimeout, StartedAt: at.Add(-30 * time.Minute)}}}
	if got, _ := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms); got.Status != model.InvestigationDone || got.LastFailure != nil {
		t.Errorf("更早的失败不提：%+v", got.LastFailure)
	}

	// 从没查出过结论：照旧 failed，lastFailure 为空
	q = &AIOpsQuery{aiopsAI: runningAnalyzer{failed: failed}}
	if got, _ := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms); got.Status != model.InvestigationFailed || got.Note != "看一下 DNS" || got.LastFailure != nil {
		t.Errorf("没有结论时照旧：%+v", got)
	}
}
