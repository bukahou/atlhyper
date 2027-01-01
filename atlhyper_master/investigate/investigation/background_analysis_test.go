package investigation

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// analysisFailuresOf 时间线里记下的深度分析没查完（routeFakeClient 不交报告，自动带出的深度分析都以这一条结束）
func analysisFailuresOf(t *testing.T, db *database.DB, id string) []aiops.InvestigationFailedDetail {
	t.Helper()
	var out []aiops.InvestigationFailedDetail
	for _, f := range failuresOf(t, db, id) {
		if f.Role == aiops.InvestigationRoleAnalysis {
			out = append(out, f)
		}
	}
	return out
}

// analyzeErrAI 深度分析调模型也出错（mockAIService 的 Analyze 什么都不给）
type analyzeErrAI struct{ *mockAIService }

func (analyzeErrAI) Analyze(context.Context, *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	return nil, errors.New("模型出错")
}

func analysisAuto(minSeverity, mode string) *database.AIRoleBudget {
	return &database.AIRoleBudget{Role: "analysis", AutoTriggerMinSeverity: minSeverity, AutoTriggerMode: mode}
}

// 摘要没做成（后台额度用完且没有备用、后台的严重度门槛没到、后台设为 off、摘要出错）：照样按深度分析自己的规则判断，
// 带出的深度分析记成这次开立 / 升级本身的触发（它就是这次自动调查）
func TestAutoDeepAnalysis_RunsWhenSummaryNotDone(t *testing.T) {
	cases := []struct {
		name       string
		background *database.AIRoleBudget
		summaryErr bool // 摘要调模型出错
	}{
		{name: "后台额度用完", background: &database.AIRoleBudget{Role: "background", DailyOutputTokenLimit: 1000, DailyOutputTokensUsed: 1200, AutoTriggerMinSeverity: "medium"}},
		{name: "后台门槛没到", background: &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "critical"}},
		{name: "后台设为 off", background: &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "off"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := casefiletest.OpenResumeDB(t)
			casefiletest.CreateBudgetIncident(t, db, "inc-x")
			putBudget(t, db, c.background)
			putBudget(t, db, analysisAuto("high", "auto"))
			svc, _ := routedAI(t, db)
			e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)

			budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-x", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
			if _, ok := e.AnalysisStatus("inc-x"); !ok {
				t.Fatal("摘要没做成时深度分析应照样自动发起")
			}
			waitAnalysisDone(t, e, "inc-x")
			reports, err := db.AIReport.ListByIncident(context.Background(), "inc-x")
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range reports {
				if r.Role == "background" {
					t.Errorf("摘要没做成，不应有后台分析的报告：%+v", r)
				}
			}
			fs := analysisFailuresOf(t, db, "inc-x")
			if len(fs) != 1 || fs[0].Trigger != aiops.TriggerIncidentCreated || !fs[0].Auto {
				t.Fatalf("深度分析记成这次开立的自动调查：%+v", fs)
			}
		})
	}
}

// analyzeAfterSummary 深度分析等排上的摘要做完再出错返回（摘要与深度分析并行，先后由它定）
type analyzeAfterSummary struct {
	*mockAIService
	wait func()
}

func (a *analyzeAfterSummary) Analyze(context.Context, *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	a.wait()
	return nil, errors.New("模型出错")
}

// 摘要调模型出错：失败照记（后台分析），深度分析照样判断；深度分析落库时摘要已确定没做成 ⇒ 记成这次升级的自动调查
func TestAutoDeepAnalysis_RunsWhenSummaryFails(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-err")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, analysisAuto("high", "auto"))
	mock := newMockAIService(throttleSummary)
	mock.completeErr = errors.New("模型出错")
	svc := &analyzeAfterSummary{mockAIService: mock}
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	bt := budgetTrigger(e, db)
	svc.wait = bt.waitSummaries // 摘要与深度分析并行：这里让摘要先确定没做成，深度分析再落库

	bt.processSync(triggerEvent{IncidentID: "inc-err", Severity: "high", Trigger: aiops.TriggerStateEscalated})
	if _, ok := e.AnalysisStatus("inc-err"); !ok {
		t.Fatal("摘要出错时深度分析应照样自动发起")
	}
	waitAnalysisDone(t, e, "inc-err")
	var bg, an int
	for _, f := range failuresOf(t, db, "inc-err") {
		switch {
		case f.Role == aiops.InvestigationRoleBackground && f.Trigger == aiops.TriggerStateEscalated:
			bg++
		case f.Role == aiops.InvestigationRoleAnalysis && f.Trigger == aiops.TriggerStateEscalated:
			an++
		}
	}
	if bg != 1 {
		t.Errorf("摘要出错照记一条（%d 条）", bg)
	}
	if an != 1 {
		t.Errorf("深度分析记成这次升级的自动调查（%d 条）", an)
	}
}

// 阳性对照：摘要没做成，但深度分析设为手动、或严重度没到深度分析的门槛 → 照旧不发起
func TestAutoDeepAnalysis_SummaryNotDoneStillFollowsAnalysisRules(t *testing.T) {
	for _, c := range []struct {
		name     string
		analysis *database.AIRoleBudget
	}{
		{"手动", analysisAuto("high", "manual")},
		{"严重度不够", analysisAuto("critical", "auto")},
		{"深度分析 off", analysisAuto("off", "auto")},
	} {
		t.Run(c.name, func(t *testing.T) {
			db := casefiletest.OpenResumeDB(t)
			casefiletest.CreateBudgetIncident(t, db, "inc-y")
			putBudget(t, db, &database.AIRoleBudget{Role: "background", DailyCallLimit: 5, DailyCallsUsed: 5, AutoTriggerMinSeverity: "medium"})
			putBudget(t, db, c.analysis)
			svc, _ := routedAI(t, db)
			e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)

			budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-y", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
			if _, ok := e.AnalysisStatus("inc-y"); ok {
				t.Fatal("深度分析自己的规则不让，不应发起")
			}
			if n := routeCallsTotal(); n != 0 {
				t.Errorf("不调模型（调了 %d 次）", n)
			}
			if n := len(budgetSkipsOf(t, db, "inc-y")); n != 1 {
				t.Errorf("后台额度用完照记一条（%d 条）", n)
			}
		})
	}
}

// 后台额度也用完、深度分析额度也用完：两个用途各记一条，不调模型
func TestAutoDeepAnalysis_BothBudgetsExhausted(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-z")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", DailyCallLimit: 5, DailyCallsUsed: 5, AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, &database.AIRoleBudget{Role: "analysis", DailyCallLimit: 1, DailyCallsUsed: 1, AutoTriggerMinSeverity: "high", AutoTriggerMode: "auto"})
	svc, _ := routedAI(t, db)
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)

	budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-z", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	if _, ok := e.AnalysisStatus("inc-z"); ok {
		t.Fatal("深度分析额度也用完，不应发起")
	}
	if n := routeCallsTotal(); n != 0 {
		t.Errorf("不调模型（调了 %d 次）", n)
	}
	roles := map[string]int{}
	for _, s := range budgetSkipsOf(t, db, "inc-z") {
		roles[s.Budget.Role]++
	}
	if roles["background"] != 1 || roles["analysis"] != 1 {
		t.Errorf("两个用途各记一条：%v", roles)
	}
}

// 后台额度够：与原来相同——先做摘要，再带出一次深度分析（记成 auto_escalation）；同一次开立的重复提交不再带出
func TestAutoDeepAnalysis_SummaryDoneUnchanged(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-ok")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, analysisAuto("high", "auto"))
	svc, _ := routedAI(t, db)
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	bt := budgetTrigger(e, db)

	evt := triggerEvent{IncidentID: "inc-ok", Severity: "high", Trigger: aiops.TriggerIncidentCreated}
	bt.processSync(evt)
	waitAnalysisDone(t, e, "inc-ok")
	bt.processSync(evt) // 5 分钟内同一起再提交：去重
	waitAnalysisDone(t, e, "inc-ok")

	reports, err := db.AIReport.ListByIncident(context.Background(), "inc-ok")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(autoRunsOf(reports)); n != 1 {
		t.Errorf("一次自动调查（%d 次）", n)
	}
	fs := analysisFailuresOf(t, db, "inc-ok")
	if len(fs) != 1 || fs[0].Trigger != aiops.TriggerAutoEscalation {
		t.Fatalf("摘要做完后带出的深度分析照旧记成 auto_escalation、只一次：%+v", fs)
	}
}

// 摘要没做成时直接做的深度分析算一次自动调查（复发限次照算）；摘要做完后带出的深度分析与摘要算同一次
func TestAutoRunsOf_CountsDeepAnalysisWithoutSummary(t *testing.T) {
	now := time.Now()
	reports := []*database.AIReport{
		{Role: "background", Trigger: aiops.TriggerIncidentCreated, CreatedAt: now.Add(-3 * time.Hour)},
		{Role: "analysis", Trigger: aiops.TriggerAutoEscalation, CreatedAt: now.Add(-3*time.Hour + time.Minute)},
		{Role: "analysis", Trigger: aiops.TriggerStateEscalated, CreatedAt: now.Add(-time.Hour), IncidentSeverity: "critical", IncidentMembers: 3},
		{Role: "analysis", Trigger: aiops.TriggerManual, CreatedAt: now.Add(-30 * time.Minute)},
		{Role: "analysis", Trigger: aiops.TriggerAutoRegroup, CreatedAt: now.Add(-20 * time.Minute)},
	}
	runs := autoRunsOf(reports)
	if len(runs) != 2 {
		t.Fatalf("两次自动调查（%d）：%+v", len(runs), runs)
	}
	if runs[0].severity != "critical" || runs[0].members != 3 {
		t.Errorf("最近一次是摘要没做成时的深度分析，严重度与成员数从它取：%+v", runs[0])
	}
}

// 复发后的升级：上一次是摘要没做成时直接做的深度分析，6 小时内不重跑（与有摘要时同一条节流）
func TestAutoDeepAnalysis_RecurrenceGateCountsDeepOnlyRun(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	ctx := context.Background()
	casefiletest.CreateBudgetIncident(t, db, "inc-r")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", DailyCallLimit: 5, DailyCallsUsed: 5, AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, analysisAuto("high", "auto"))
	if err := db.AIReport.Create(ctx, &database.AIReport{IncidentID: "inc-r", ClusterID: "cluster-1", Role: "analysis", Trigger: aiops.TriggerIncidentCreated,
		IncidentSeverity: "high", CreatedAt: time.Now().Add(-10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	svc, _ := routedAI(t, db)
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)

	budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-r", Severity: "high", Trigger: aiops.TriggerStateEscalated, Recurrence: 1})
	if _, ok := e.AnalysisStatus("inc-r"); ok {
		t.Fatal("刚自动调查过（深度分析），复发后不重跑")
	}
	timeline, err := db.AIOpsIncident.GetTimeline(ctx, "inc-r")
	if err != nil {
		t.Fatal(err)
	}
	interval := 0
	for _, row := range timeline {
		if row.EventType == aiops.TimelineInvestigationSkipped {
			interval++
		}
	}
	if interval != 1 {
		t.Errorf("时间线记一条没有重新自动调查（%d 条）", interval)
	}
}
