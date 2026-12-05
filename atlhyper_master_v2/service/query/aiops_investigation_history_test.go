package query

import (
	"context"
	"strconv"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

type reportsOf struct {
	database.AIReportRepository
	list []*database.AIReport
}

func (r reportsOf) ListByIncident(context.Context, string) ([]*database.AIReport, error) {
	return r.list, nil
}

// 调查结果带这一次是谁、带了什么说明发起的，说明的上限，以及同一事件以前的几次深度分析（新的在前，不含正在显示的这份）
func TestGetIncidentInvestigation_NoteAndHistory(t *testing.T) {
	at := time.Date(2026, 12, 4, 11, 47, 0, 0, time.UTC)
	findings := func(root string, conf float64) string {
		return `{"summary":"s","rootCause":{"statement":"` + root + `"},"confirmed":[],"ruledOut":[],"open":[],"confidence":` + strconv.FormatFloat(conf, 'f', -1, 64) + `}`
	}
	list := []*database.AIReport{
		{ID: 43, Role: "analysis", Trigger: "manual", RequestedBy: "alice", Note: "dd 是故意的", CreatedAt: at.Add(10 * time.Minute), Findings: findings("上限太小", 0.9), Proposals: "[]"},
		{ID: 42, Role: "background", CreatedAt: at.Add(5 * time.Minute), Summary: "后台摘要"},
		{ID: 41, Role: "analysis", Trigger: "auto_escalation", CreatedAt: at, Findings: findings("内存上限 16Mi 不够", 0.88), Proposals: "[]"},
		{ID: 40, Role: "analysis", Trigger: "manual", CreatedAt: at.Add(-time.Hour), RootCauseAnalysis: "旧的文字结论"},
	}
	q := &AIOpsQuery{aiReportRepo: reportsOf{list: list}}
	got, err := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationDone || got.ReportID != 43 || got.RequestedBy != "alice" || got.Note != "dd 是故意的" || got.NoteMaxLength != enricher.MaxAnalysisNote {
		t.Fatalf("这一次：%+v", got)
	}
	if len(got.History) != 2 || got.History[0].ReportID != 41 || got.History[0].RootCause != "内存上限 16Mi 不够" || got.History[0].Confidence != 0.88 ||
		!got.History[0].Structured || got.History[1].ReportID != 40 || got.History[1].RootCause != "旧的文字结论" || got.History[1].Structured {
		t.Errorf("以前的几次：%+v", got.History)
	}

	// 正在查：谁、带了什么说明来自进行中的状态；以前的几次是全部深度分析
	job := enricher.AnalysisJob{IncidentID: "inc-1", State: enricher.JobRunning, StartedAt: at.Add(20 * time.Minute), RequestedBy: "bob", Note: "再看一次"}
	q.aiopsAI = runningAnalyzer{job: job}
	got, err = q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationRunning || got.RequestedBy != "bob" || got.Note != "再看一次" || len(got.History) != 3 || got.History[0].ReportID != 43 {
		t.Errorf("正在查：%+v", got)
	}

	// 没查过：空的以前列表、照样给上限
	q = &AIOpsQuery{}
	if got, _ := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms); got.History == nil || len(got.History) != 0 || got.NoteMaxLength != enricher.MaxAnalysisNote {
		t.Errorf("没查过：%+v", got)
	}
}
