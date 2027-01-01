package investigation

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// watchLevelEnricher 真的档位服务（与线上同一份：0 档把深度分析的触发方式写成手动）+ 真的 AI 服务（模型换成 routeFakeProvider）。
// 后台摘要的门槛设成 medium（不是 off），深度分析的门槛 high
func watchLevelEnricher(t *testing.T, level int) (*Enricher, *database.DB) {
	t.Helper()
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-w")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, analysisAuto("high", "auto"))
	svc, _ := routedAI(t, db)
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	autonomy := actions.NewAutonomyService(db.AIAutonomy, db.AIRoleBudget, model.AutonomyLimits{})
	if _, err := autonomy.SetAutonomy(context.Background(), model.AutonomyUpdate{Level: &level}, "admin"); err != nil {
		t.Fatal(err)
	}
	e.SetAutoModelGate(autonomy)
	return e, db
}

// 只看档：开立、升级、严重度升档、重启后接着定，都不调模型（后台摘要的门槛不是 off 也一样）；
// 调查档照旧调（阳性对照：同一套设置，只差档位）
func TestWatchLevel_NoAutomaticModelCalls(t *testing.T) {
	triggers := []triggerEvent{
		{IncidentID: "inc-w", Severity: "high", Trigger: aiops.TriggerIncidentCreated},
		{IncidentID: "inc-w", Severity: "critical", Trigger: aiops.TriggerStateEscalated},
		{IncidentID: "inc-w", Severity: "critical", Trigger: aiops.TriggerSeverityRaised, FromSeverity: "medium"},
	}
	for _, evt := range triggers {
		t.Run(evt.Trigger+"/只看", func(t *testing.T) {
			e, db := watchLevelEnricher(t, model.AutonomyWatch)
			budgetTrigger(e, db).processSync(evt)
			if _, ok := e.AnalysisStatus("inc-w"); ok {
				t.Error("只看档不应自动发起深度分析")
			}
			if n := routeCallsTotal(); n != 0 {
				t.Errorf("只看档不应调模型，调了 %d 次", n)
			}
		})
		t.Run(evt.Trigger+"/调查", func(t *testing.T) {
			e, db := watchLevelEnricher(t, model.AutonomyInvestigate)
			budgetTrigger(e, db).processSync(evt)
			if _, ok := e.AnalysisStatus("inc-w"); ok {
				waitAnalysisDone(t, e, "inc-w")
			}
			if n := routeCallsTotal(); n == 0 {
				t.Error("调查档应照旧自动调模型")
			}
		})
	}
}

// 摘要排上队之后档位改成了只看：调模型之前再看一次，不再做（按没做成计）
func TestWatchLevel_QueuedSummarySkipped(t *testing.T) {
	e, db := watchLevelEnricher(t, model.AutonomyWatch)
	if budgetTrigger(e, db).runSummary(triggerEvent{IncidentID: "inc-w", Severity: "high", Trigger: aiops.TriggerIncidentCreated}) {
		t.Error("只看档下排着的摘要不应做成")
	}
	if n := routeCallsTotal(); n != 0 {
		t.Errorf("只看档不应调模型，调了 %d 次", n)
	}
}

// 人发起的照常：只看档下人点的摘要（提问里的工具）与人点的调查都调模型
func TestWatchLevel_HumanRequestsStillCallModel(t *testing.T) {
	e, _ := watchLevelEnricher(t, model.AutonomyWatch)
	if _, err := e.Summarize(context.Background(), "inc-w"); err != nil {
		t.Fatal(err)
	}
	if n := routeCallsTotal(); n != 1 {
		t.Errorf("人点的摘要应调一次模型，调了 %d 次", n)
	}
	if !e.TriggerAnalysis(AnalysisRequest{IncidentID: "inc-w", Trigger: aiops.TriggerManual, RequestedBy: "alice"}) {
		t.Fatal("人点的调查应发起")
	}
	waitAnalysisDone(t, e, "inc-w")
	if n := routeCallsTotal(); n < 2 {
		t.Errorf("人点的调查应调模型，共 %d 次", n)
	}
}
