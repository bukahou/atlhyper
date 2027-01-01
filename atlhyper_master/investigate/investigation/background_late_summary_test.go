package investigation

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 摘要在深度分析落库之后才失败（如摘要卡到超时）：落库时深度分析记成 auto_escalation（由摘要代表这次自动调查），
// 摘要失败后改记成这次开立的触发，这次自动调查算一次（复发限次、按对象每天上限按它数）
func TestAutoDeepAnalysis_SummaryFailsAfterAnalysisSaved(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-late")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, analysisAuto("high", "auto"))
	svc := newGatedAI()
	svc.completeErr = errors.New("模型出错")
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	bt := budgetTrigger(e, db)

	bt.process(triggerEvent{IncidentID: "inc-late", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	select {
	case <-svc.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("摘要没开始")
	}
	waitAnalysisDone(t, e, "inc-late")
	reports := reportsOf(t, db, "inc-late")
	if len(reports) != 1 || reports[0].Role != "analysis" || reports[0].Trigger != aiops.TriggerAutoEscalation {
		t.Fatalf("摘要还没结果时深度分析记成 auto_escalation：%+v", reports)
	}

	close(svc.release) // 摘要这才失败
	bt.waitSummaries()
	reports = reportsOf(t, db, "inc-late")
	if len(reports) != 1 || reports[0].Role != "analysis" {
		t.Fatalf("只有深度分析那一份：%+v", reports)
	}
	if reports[0].Trigger != aiops.TriggerIncidentCreated {
		t.Errorf("摘要失败后深度分析改记成这次开立的触发：%q", reports[0].Trigger)
	}
	if n := len(autoRunsOf(reports)); n != 1 {
		t.Errorf("这次自动调查算一次（%d 次）", n)
	}
}

// 阳性对照：摘要在深度分析落库之后做成了 —— 深度分析仍是 auto_escalation，算一次的是摘要那一份（不改）
func TestAutoDeepAnalysis_SummarySucceedsAfterAnalysisSaved(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-ok")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, analysisAuto("high", "auto"))
	svc := newGatedAI()
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	bt := budgetTrigger(e, db)

	bt.process(triggerEvent{IncidentID: "inc-ok", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	<-svc.entered
	waitAnalysisDone(t, e, "inc-ok")
	close(svc.release)
	bt.waitSummaries()

	roles := map[string]string{}
	reports := reportsOf(t, db, "inc-ok")
	for _, r := range reports {
		roles[r.Role] = r.Trigger
	}
	if len(reports) != 2 || roles["analysis"] != aiops.TriggerAutoEscalation || roles["background"] != aiops.TriggerIncidentCreated {
		t.Fatalf("摘要与深度分析各一行：%v", roles)
	}
	if n := len(autoRunsOf(reports)); n != 1 {
		t.Errorf("这次自动调查算一次（%d 次）", n)
	}
}

func reportsOf(t *testing.T, db *database.DB, id string) []*database.AIReport {
	t.Helper()
	reports, err := db.AIReport.ListByIncident(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return reports
}
