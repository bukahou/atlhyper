package incidents

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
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
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

// failingAI 深度分析一律以 err 结束（只实现分析用到的两个方法）
type failingAI struct {
	ai.AIService
	err error
}

func (failingAI) Tools() *toolkit.Registry { return toolkit.NewRegistry() }
func (f failingAI) Analyze(context.Context, *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	return nil, f.err
}

func openInvestigationDB(t *testing.T) *database.DB {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db
}

// failOnce 用一个新的 Enricher 发起一次必然失败的深度分析，等它结束
func failOnce(t *testing.T, db *database.DB, err error, req investigation.AnalysisRequest) {
	t.Helper()
	e := investigation.NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, failingAI{err: err})
	if !e.TriggerAnalysis(req) {
		t.Fatal("应启动")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		job, ok := e.AnalysisStatus(req.IncidentID)
		if ok && job.State != investigation.JobRunning {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("深度分析没在 5 秒内结束")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// restartedQuery 主控重启后的读法：新的 Enricher（内存里什么也没有）+ 同一个库
func restartedQuery(db *database.DB) *AIOpsQuery {
	return NewAIOpsQuery(nil, nil, investigation.NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, failingAI{}), db.AIReport)
}

func failedRows(t *testing.T, db *database.DB, id string) []aiops.InvestigationFailedDetail {
	t.Helper()
	rows, err := db.AIOpsIncident.GetTimeline(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []aiops.InvestigationFailedDetail
	for _, row := range rows {
		if row.EventType != aiops.TimelineInvestigationFailed {
			continue
		}
		var d aiops.InvestigationFailedDetail
		if err := json.Unmarshal([]byte(row.Detail), &d); err != nil {
			t.Fatalf("时间线那一条读不出：%v（%s）", err, row.Detail)
		}
		out = append(out, d)
	}
	return out
}

func createIncident(t *testing.T, db *database.DB, id string) {
	t.Helper()
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if err := db.AIOpsIncident.CreateIncident(context.Background(), &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "incident",
		Severity: "high", Subject: "shop/deployment/web", Source: database.IncidentSourceDetected, StartedAt: at, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
}

func createConclusion(t *testing.T, db *database.DB, id string, at time.Time, rootCause string) int64 {
	t.Helper()
	r := &database.AIReport{IncidentID: id, ClusterID: "cluster-1", Role: "analysis", Trigger: aiops.TriggerManual, RequestedBy: "alice",
		Findings: fmt.Sprintf(`{"summary":"s","rootCause":{"statement":%q},"confirmed":[],"ruledOut":[],"open":[],"confidence":0.8}`, rootCause), Proposals: "[]", CreatedAt: at}
	if err := db.AIReport.Create(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	return r.ID
}

// 有结论之后人点的重新调查没查完：时间线记一条（错误码、谁、补充说明、人点的）；主控重启后结论仍是上一份、lastFailure 仍在。
// 之后又查出新结论：lastFailure 为空，时间线那一条还在
func TestInvestigationFailure_SurvivesRestart(t *testing.T) {
	db := openInvestigationDB(t)
	ctx := context.Background()
	createIncident(t, db, "inc-1")
	first := createConclusion(t, db, "inc-1", time.Now().UTC().Add(-30*time.Minute), "隧道断了")

	failOnce(t, db, fmt.Errorf("调模型: %w", ai.ErrBudgetExhausted), investigation.AnalysisRequest{IncidentID: "inc-1", Trigger: aiops.TriggerManual,
		RequestedBy: "bob", Note: "看一下 DNS"})

	rows := failedRows(t, db, "inc-1")
	if len(rows) != 1 {
		t.Fatalf("时间线应有一条 investigation_failed：%+v", rows)
	}
	if d := rows[0]; d.ErrorCode != ai.CodeBudgetExhausted || d.RequestedBy != "bob" || d.Note != "看一下 DNS" || d.Auto || d.Trigger != aiops.TriggerManual ||
		d.Role != aiops.InvestigationRoleAnalysis || d.StartedAt.IsZero() {
		t.Fatalf("那一条的内容：%+v", d)
	}

	got, err := restartedQuery(db).GetIncidentInvestigation(ctx, "inc-1", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationDone || got.ReportID != first || got.Findings.RootCause.Statement != "隧道断了" || len(got.History) != 0 {
		t.Fatalf("重启后结论仍是上一份：%+v", got)
	}
	f := got.LastFailure
	if f == nil || f.ErrorCode != ai.CodeBudgetExhausted || f.RequestedBy != "bob" || f.Note != "看一下 DNS" || f.StartedAt != rows[0].StartedAt.UTC().Format(time.RFC3339) {
		t.Fatalf("重启后 lastFailure 仍在：%+v", f)
	}

	// 再失败一次：各记一条，不合并；lastFailure 是最近那一次
	failOnce(t, db, fmt.Errorf("调模型: %w", ai.ErrBudgetExhausted), investigation.AnalysisRequest{IncidentID: "inc-1", Trigger: aiops.TriggerManual, RequestedBy: "carol"})
	if n := len(failedRows(t, db, "inc-1")); n != 2 {
		t.Fatalf("连着失败两次记两条（%d 条）", n)
	}
	if got, _ := restartedQuery(db).GetIncidentInvestigation(ctx, "inc-1", allowAllPerms); got.LastFailure == nil || got.LastFailure.RequestedBy != "carol" || got.LastFailure.Note != "" {
		t.Errorf("lastFailure 是最近那一次：%+v", got.LastFailure)
	}

	// 之后又查出了新结论：不再提没查完的那一次，时间线那两条还在
	second := createConclusion(t, db, "inc-1", time.Now().UTC().Add(time.Second), "证书过期")
	got, err = restartedQuery(db).GetIncidentInvestigation(ctx, "inc-1", allowAllPerms)
	if err != nil || got.ReportID != second || got.LastFailure != nil {
		t.Fatalf("新结论之后 lastFailure 为空：%+v（%v）", got, err)
	}
	if n := len(failedRows(t, db, "inc-1")); n != 2 {
		t.Errorf("时间线那两条还在（%d 条）", n)
	}
}

// 从没查出过结论、第一次就失败：重启后状态仍是 failed，原因（错误码、退回了几次、哪几栏）、谁、说明都读得出
func TestInvestigationFailure_FirstRunFailedSurvivesRestart(t *testing.T) {
	db := openInvestigationDB(t)
	createIncident(t, db, "inc-2")
	rejected := &ai.ReportRejectedError{Rejections: 3, Issues: []toolkit.ParamIssue{{Field: "proposals[0].change", Category: toolkit.IssueInvalidValue, Section: report.SectionChange}}}
	failOnce(t, db, rejected, investigation.AnalysisRequest{IncidentID: "inc-2", Trigger: aiops.TriggerManual, RequestedBy: "bob", Note: "dd 是故意的"})

	got, err := restartedQuery(db).GetIncidentInvestigation(context.Background(), "inc-2", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationFailed || got.ErrorCode != ai.CodeReportRejected || got.ReportRejections != 3 ||
		!reflect.DeepEqual(got.RejectedParts, []string{report.SectionChange}) || got.RequestedBy != "bob" || got.Note != "dd 是故意的" || got.StartedAt == "" {
		t.Fatalf("重启后仍是 failed：%+v", got)
	}
	if got.Steps == nil || got.LastFailure != nil {
		t.Errorf("重启后没有这一次的步骤（只在内存里）：给空数组；没有 lastFailure：%+v", got)
	}
}
