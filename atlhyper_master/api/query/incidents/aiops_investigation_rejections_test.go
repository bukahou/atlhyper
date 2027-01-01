package incidents

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// rejectingAI 深度分析交了两次报告都被退回（各步经 OnStep 报出来），到收尾也没交上
type rejectingAI struct{ failingAI }

func (rejectingAI) Analyze(_ context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	last := []toolkit.ParamIssue{{Field: "confirmed[0].basis", Category: toolkit.IssueTooLong, Section: report.SectionConfirmed, Detail: "超过 300 字（有 410 字）"}}
	req.OnStep(ai.AnalyzeStep{Round: 1, ToolCalls: []ai.ToolCallRecord{{Tool: "get_events", Params: `{}`, ResultSummary: "3 条",
		Access: &toolkit.Access{Permission: "events.read", Sensitivity: toolkit.S0Shape}}}})
	req.OnStep(ai.AnalyzeStep{Round: 2, ToolCalls: []ai.ToolCallRecord{{Tool: report.ReportName, Params: `{}`, ResultSummary: "执行失败",
		Access: &toolkit.Access{Sensitivity: toolkit.S0Shape}, Issues: []toolkit.ParamIssue{
			{Field: "proposals[0].change.image", Category: toolkit.IssueInvalidValue, Section: report.SectionChange, Value: "shop/web:latest", Detail: "写成 shop/web:latest，镜像要带明确的版本"},
			{Field: "rootCause.statement", Category: toolkit.IssueEmpty, Section: report.SectionRootCause, Detail: "不能为空"}}}}})
	req.OnStep(ai.AnalyzeStep{Round: 3, ToolCalls: []ai.ToolCallRecord{{Tool: report.ReportName, Params: `{}`, ResultSummary: "执行失败",
		Access: &toolkit.Access{Sensitivity: toolkit.S0Shape}, Issues: last}}})
	return &ai.AnalyzeResult{End: ai.EndReportRejected, ReportRejections: 2, LastReportIssues: last}, nil
}

func rejectOnce(t *testing.T, db *database.DB, id string) *investigation.Enricher {
	t.Helper()
	e := investigation.NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, rejectingAI{})
	if !e.TriggerAnalysis(investigation.AnalysisRequest{IncidentID: id, Trigger: aiops.TriggerManual, RequestedBy: "bob"}) {
		t.Fatal("应启动")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if job, ok := e.AnalysisStatus(id); ok && job.State != investigation.JobRunning {
			return e
		}
		if time.Now().After(deadline) {
			t.Fatal("深度分析没在 5 秒内结束")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

var wantRejected = []aiops.InvestigationRejectedPoint{
	{Round: 2, Field: "proposals[0].change.image", Section: report.SectionChange, Category: toolkit.IssueInvalidValue, Detail: "写成 shop/web:latest，镜像要带明确的版本"},
	{Round: 2, Field: "rootCause.statement", Section: report.SectionRootCause, Category: toolkit.IssueEmpty, Detail: "不能为空"},
	{Round: 3, Field: "confirmed[0].basis", Section: report.SectionConfirmed, Category: toolkit.IssueTooLong, Detail: "超过 300 字（有 410 字）"},
}

func samePoints(got []aiops.InvestigationRejectedPoint, want []aiops.InvestigationRejectedPoint, withDetail bool) error {
	if len(got) != len(want) {
		return fmt.Errorf("%d 处，应为 %d 处：%+v", len(got), len(want), got)
	}
	for i := range want {
		w := want[i]
		if !withDetail {
			w.Detail = ""
		}
		if got[i] != w {
			return fmt.Errorf("第 %d 处：%+v，应为 %+v", i, got[i], w)
		}
	}
	return nil
}

// 报告都被退回而没查完：每一处被退回的地方（第几轮、哪一栏、哪一类、原因）随时间线那一条存下；
// 没重启时各步还在（退回的各处在各步里），重启后各步没了、读库里存下的各处；没有结论权限的拿不到原因
func TestInvestigationFailure_RejectionsSurviveRestart(t *testing.T) {
	db := openInvestigationDB(t)
	ctx := context.Background()
	createIncident(t, db, "inc-r")
	e := rejectOnce(t, db, "inc-r")

	rows := failedRows(t, db, "inc-r")
	if len(rows) != 1 {
		t.Fatalf("应记一条：%+v", rows)
	}
	if err := samePoints(rows[0].Rejections, wantRejected, true); err != nil {
		t.Fatalf("时间线那一条存下各处：%v", err)
	}

	live, err := NewAIOpsQuery(nil, nil, e, db.AIReport).GetIncidentInvestigation(ctx, "inc-r", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if live.Status != model.InvestigationFailed || len(live.Steps) != 3 || live.RejectedAt != model.RejectedAtSteps || len(live.Rejections) != 0 {
		t.Fatalf("没重启：各步还在，退回的各处看各步：%+v", live)
	}

	got, err := restartedQuery(db).GetIncidentInvestigation(ctx, "inc-r", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationFailed || len(got.Steps) != 0 || got.RejectedAt != model.RejectedAtList {
		t.Fatalf("重启后：没有各步、退回的各处在列表里：%+v", got)
	}
	if err := samePoints(got.Rejections, wantRejected, true); err != nil {
		t.Fatalf("重启后读得出：%v", err)
	}

	denied, err := restartedQuery(db).GetIncidentInvestigation(ctx, "inc-r", func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if err := samePoints(denied.Rejections, wantRejected, false); err != nil {
		t.Errorf("没有结论权限：原因清空，位置、栏、类别照给：%v", err)
	}
}

// 不是因为报告被退回（如超时），重启后没有各步也没有退回的各处：不指向下面
func TestInvestigationFailure_NothingBelowAfterRestart(t *testing.T) {
	db := openInvestigationDB(t)
	createIncident(t, db, "inc-t")
	failOnce(t, db, fmt.Errorf("调模型: %w", context.DeadlineExceeded), investigation.AnalysisRequest{IncidentID: "inc-t", Trigger: aiops.TriggerManual})
	got, err := restartedQuery(db).GetIncidentInvestigation(context.Background(), "inc-t", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationFailed || got.RejectedAt != model.RejectedAtNone || got.Rejections == nil || len(got.Rejections) != 0 {
		t.Fatalf("没有可指向的：%+v", got)
	}
}

// 有结论之后再查、报告都被退回：lastFailure 带上被退回的各处（重启后照样）
func TestInvestigationLastFailure_CarriesRejections(t *testing.T) {
	db := openInvestigationDB(t)
	createIncident(t, db, "inc-l")
	createConclusion(t, db, "inc-l", time.Now().UTC().Add(-30*time.Minute), "隧道断了")
	rejectOnce(t, db, "inc-l")
	got, err := restartedQuery(db).GetIncidentInvestigation(context.Background(), "inc-l", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationDone || got.LastFailure == nil {
		t.Fatalf("结论仍是上一份、带 lastFailure：%+v", got)
	}
	if err := samePoints(got.LastFailure.Rejections, wantRejected, true); err != nil {
		t.Errorf("lastFailure 的各处：%v", err)
	}
}
