package investigation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/budget"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

func budgetSkipsOf(t *testing.T, db *database.DB, id string) []aiops.InvestigationSkip {
	t.Helper()
	rows, err := db.AIOpsIncident.GetTimeline(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []aiops.InvestigationSkip
	for _, row := range rows {
		if row.EventType != aiops.TimelineInvestigationSkipped {
			continue
		}
		var d aiops.InvestigationSkip
		if err := json.Unmarshal([]byte(row.Detail), &d); err != nil {
			t.Fatal(err)
		}
		if d.Reason == aiops.InvestigationSkipBudget {
			out = append(out, d)
		}
	}
	return out
}

func putBudget(t *testing.T, db *database.DB, b *database.AIRoleBudget) {
	t.Helper()
	now := time.Now().UTC()
	b.DailyResetAt, b.MonthlyResetAt = &now, &now // 当前周期内（不跨日清零）
	if err := db.AIRoleBudget.Upsert(context.Background(), b); err != nil {
		t.Fatal(err)
	}
}

func createBudgetIncident(t *testing.T, db *database.DB, id string) {
	t.Helper()
	at := time.Now().UTC().Add(-60 * time.Second).Truncate(time.Second)
	if err := db.AIOpsIncident.CreateIncident(context.Background(), &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "warning", Severity: "high",
		Subject: "shop/deployment/" + id, Source: database.IncidentSourceCondition, ConditionID: "cond-" + id, StartedAt: at, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
}

func budgetTrigger(e *Enricher, db *database.DB) *backgroundTrigger {
	return &backgroundTrigger{enricher: e, budgets: budget.NewLedger(db.AIRoleBudget), location: time.UTC, seen: map[autoDedupKey]time.Time{}}
}

// 后台分析的额度用完、没配备用提供商：不调模型，时间线记一条 investigation_skipped（budget，哪个用途、每天 / 每月、哪一项）；
// 同一起再触发不重复记；重启后接着定时算已定（不再试）
func TestAutoInvestigation_BudgetSkipRecorded(t *testing.T) {
	db := openResumeDB(t)
	createBudgetIncident(t, db, "inc-b")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", DailyCallLimit: 5, DailyCallsUsed: 5, AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, analysisAuto("high", "manual")) // 只看后台分析（摘要没做成时深度分析照样判断，见 background_analysis_test.go）

	svc, _ := routedAI(t, db) // 没配备用提供商
	e := NewEnricher(db.AIOpsIncident, db.AIReport, svc)
	budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-b", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	if n := routeCallsTotal(); n != 0 {
		t.Fatalf("额度用完不调模型（调了 %d 次）", n)
	}
	skips := budgetSkipsOf(t, db, "inc-b")
	if len(skips) != 1 || skips[0].Budget == nil || skips[0].Budget.Role != "background" || skips[0].Budget.Period != budget.PeriodDaily ||
		skips[0].Budget.Limit != budget.LimitCalls || skips[0].Budget.ResetsAt.IsZero() {
		t.Fatalf("应记一条 budget：%+v", skips)
	}

	// 升级再触发（新的去重表，等于过了 5 分钟）：同一原因不重复记
	budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-b", Severity: "high", Trigger: aiops.TriggerStateEscalated})
	if n := len(budgetSkipsOf(t, db, "inc-b")); n != 1 {
		t.Errorf("同一起同一原因只记一次（%d 条）", n)
	}

	restartWith(t, db, ai.NewService(ai.ServiceConfig{}, db.AIProvider, db.AIModel, db.AIRoleBudget, db.AIConversation, db.AIMessage))
	if n := routeCallsTotal(); n != 0 {
		t.Errorf("记过额度用完的，重启后不再试（调了 %d 次）", n)
	}
	if n := len(budgetSkipsOf(t, db, "inc-b")); n != 1 {
		t.Errorf("重启后不重复记（%d 条）", n)
	}
}

// 后台分析做完、深度分析的额度用完（没配备用提供商）：记一条 budget（深度分析、每月、输出 token）
func TestAutoDeepAnalysis_BudgetSkipRecorded(t *testing.T) {
	db := openResumeDB(t)
	createBudgetIncident(t, db, "inc-d")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, &database.AIRoleBudget{Role: "analysis", MonthlyOutputTokenLimit: 1000, MonthlyOutputTokensUsed: 1200, AutoTriggerMinSeverity: "high", AutoTriggerMode: "auto"})

	svc, _ := routedAI(t, db) // 没配备用提供商
	e := NewEnricher(db.AIOpsIncident, db.AIReport, svc)
	budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-d", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	if n := routeCallsTo("primary"); n != 1 {
		t.Fatalf("后台分析照常调一次（%d 次）", n)
	}
	if _, running := e.AnalysisStatus("inc-d"); running {
		t.Fatal("深度分析额度用完，不应发起")
	}
	skips := budgetSkipsOf(t, db, "inc-d")
	if len(skips) != 1 || skips[0].Budget == nil || skips[0].Budget.Role != "analysis" || skips[0].Budget.Period != budget.PeriodMonthly ||
		skips[0].Budget.Limit != budget.LimitOutputTokens {
		t.Fatalf("应记一条深度分析的 budget：%+v", skips)
	}
}

// 严重度不够、手动模式、AI 没配：照旧不记
func TestAutoInvestigation_BudgetSkipNotRecordedOtherwise(t *testing.T) {
	db := openResumeDB(t)

	// 严重度不够（额度也用完了）：严重度先挡掉，不记
	createBudgetIncident(t, db, "inc-low")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", DailyCallLimit: 1, DailyCallsUsed: 1, AutoTriggerMinSeverity: "critical"})
	putBudget(t, db, analysisAuto("high", "manual")) // 只看后台分析
	e := NewEnricher(db.AIOpsIncident, db.AIReport, newMockAIService(`{}`))
	budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-low", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	if n := len(budgetSkipsOf(t, db, "inc-low")); n != 0 {
		t.Errorf("严重度不够不记（%d 条）", n)
	}

	// 深度分析手动模式（额度也用完了）：不记
	createBudgetIncident(t, db, "inc-man")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, &database.AIRoleBudget{Role: "analysis", DailyCallLimit: 1, DailyCallsUsed: 1, AutoTriggerMinSeverity: "high", AutoTriggerMode: "manual"})
	e = NewEnricher(db.AIOpsIncident, db.AIReport, newMockAIService(throttleSummary))
	budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-man", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	if n := len(budgetSkipsOf(t, db, "inc-man")); n != 0 {
		t.Errorf("手动模式不记（%d 条）", n)
	}

	// AI 没配（额度还有）：调用时失败，既不记没查完也不记额度
	createBudgetIncident(t, db, "inc-unc")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	e = NewEnricher(db.AIOpsIncident, db.AIReport, newMockAIServiceErr(ai.ErrRoleNotAssigned))
	budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-unc", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	if n := len(budgetSkipsOf(t, db, "inc-unc")) + len(failuresOf(t, db, "inc-unc")); n != 0 {
		t.Errorf("AI 没配不记（%d 条）", n)
	}
}

// 给模型的时间线：额度用完那一条写成话（哪个用途、每天 / 每月、哪一项），不给代码
func TestTimelineText_BudgetSkip(t *testing.T) {
	text := timelineText(&database.AIOpsIncidentTimeline{EventType: aiops.TimelineInvestigationSkipped,
		Detail: `{"reason":"budget","lastAt":"0001-01-01T00:00:00Z","runs":0,"afterSeconds":0,"perDay":0,"budget":{"role":"analysis","period":"daily","limit":"calls","resetsAt":"2026-12-09T00:00:00Z"}}`})
	for _, want := range []string{"额度", "没有自动做深度分析", "每天", "次数"} {
		if !strings.Contains(text, want) {
			t.Errorf("缺「%s」：%s", want, text)
		}
	}
	for _, code := range []string{"budget", "analysis", "daily", "calls", "{"} {
		if strings.Contains(text, code) {
			t.Errorf("不给代码「%s」：%s", code, text)
		}
	}
}

// 调查卡「还没查过」的原因只认深度分析的额度：后台分析（摘要）的额度用完不挡深度分析，不是没调查的原因
func TestLatestBudgetSkip_OnlyAnalysisRole(t *testing.T) {
	db := openResumeDB(t)
	ctx := context.Background()
	createBudgetIncident(t, db, "inc-l")
	e := NewEnricher(db.AIOpsIncident, db.AIReport, newMockAIService(`{}`))
	bg := &aiops.BudgetExhaustion{Role: "background", Period: budget.PeriodDaily, Limit: budget.LimitOutputTokens, ResetsAt: time.Now().Add(time.Hour)}
	e.skipBudget(ctx, "inc-l", bg)
	got, err := e.LatestBudgetSkip(ctx, "inc-l")
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("只有摘要的额度用完：不算没调查的原因：%+v", got)
	}
	an := &aiops.BudgetExhaustion{Role: "analysis", Period: budget.PeriodMonthly, Limit: budget.LimitCalls, ResetsAt: time.Now().Add(time.Hour)}
	e.skipBudget(ctx, "inc-l", an)
	got, err = e.LatestBudgetSkip(ctx, "inc-l")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Budget == nil || got.Budget.Role != "analysis" {
		t.Fatalf("深度分析的额度用完：是没调查的原因：%+v", got)
	}
}

// processSync 交给工作协程的一次处理，并等排上的摘要做完（摘要在自己的协程里做，不占工作协程）
func (bt *backgroundTrigger) processSync(evt triggerEvent) {
	bt.process(evt)
	bt.waitSummaries()
}
