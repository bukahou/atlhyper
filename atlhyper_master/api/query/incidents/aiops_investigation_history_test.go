package incidents

import (
	"context"
	"strconv"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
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
		{ID: 39, Role: "analysis", Trigger: "manual", CreatedAt: at.Add(-2 * time.Hour), Findings: `{"summary":"s","causes":{"direct":{"statement":"内存超限被终止","entityKey":"","confidence":0.9,"clear":true},` +
			`"root":{"statement":"","entityKey":"","confidence":0.2,"clear":false},"gap":"差曲线"},"rootCause":{"statement":"一段话"},"confirmed":[],"ruledOut":[],"open":[],"confidence":0.2}`},
	}
	q := &AIOpsQuery{aiReportRepo: reportsOf{list: list}}
	got, err := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationDone || got.ReportID != 43 || got.RequestedBy != "alice" || got.Note != "dd 是故意的" || got.NoteMaxLength != investigation.MaxAnalysisNote {
		t.Fatalf("这一次：%+v", got)
	}
	if len(got.History) != 3 || got.History[0].ReportID != 41 || got.History[0].RootCause != "内存上限 16Mi 不够" || got.History[0].Confidence != 0.88 ||
		!got.History[0].Structured || got.History[1].ReportID != 40 || got.History[1].RootCause != "旧的文字结论" || got.History[1].Structured {
		t.Errorf("以前的几次：%+v", got.History)
	}
	// 分两栏的另给那一句与它是哪一样；只有一段话的没有这一项
	if h := got.History[2]; h.Lead == nil || h.Lead.Kind != model.CauseKindDirect || h.Lead.Statement != "内存超限被终止" || h.Lead.Confidence != 0.9 || h.RootCause != "一段话" || h.Confidence != 0.2 {
		t.Errorf("以前那次分两栏的：%+v", h)
	}
	if got.History[0].Lead != nil || got.History[1].Lead != nil {
		t.Errorf("只有一段话的不分哪一样：%+v", got.History)
	}

	// 正在查：谁、带了什么说明来自进行中的状态；以前的几次是全部深度分析
	job := investigation.AnalysisJob{IncidentID: "inc-1", State: investigation.JobRunning, StartedAt: at.Add(20 * time.Minute), RequestedBy: "bob", Note: "再看一次"}
	q.aiopsAI = runningAnalyzer{job: job}
	got, err = q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationRunning || got.RequestedBy != "bob" || got.Note != "再看一次" || len(got.History) != 4 || got.History[0].ReportID != 43 {
		t.Errorf("正在查：%+v", got)
	}

	// 没查过：空的以前列表、照样给上限
	q = &AIOpsQuery{}
	if got, _ := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms); got.History == nil || len(got.History) != 0 || got.NoteMaxLength != investigation.MaxAnalysisNote {
		t.Errorf("没查过：%+v", got)
	}
}
