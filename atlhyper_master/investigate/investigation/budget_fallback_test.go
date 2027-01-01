package investigation

import (
	"context"
	"errors"
	"sync"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/budget"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// routeFakeProvider 测试用的提供商类型：按建客户端时的模型名记下每次调模型（主、备用分得清）
const routeFakeProvider = "route-fake-enricher"

var routeCalls = struct {
	sync.Mutex
	byModel map[string]int
}{byModel: map[string]int{}}

func init() {
	llm.Register(llm.Vendor{ID: routeFakeProvider, New: func(cfg llm.Config) (llm.LLMClient, error) {
		return &routeFakeClient{model: cfg.Model}, nil
	}})
}

type routeFakeClient struct{ model string }

// ChatStream 只给了交初步看法的工具时用它交一份，其余只写文字
func (c *routeFakeClient) ChatStream(_ context.Context, req *llm.Request) (<-chan *llm.Chunk, error) {
	routeCalls.Lock()
	routeCalls.byModel[c.model]++
	routeCalls.Unlock()
	ch := make(chan *llm.Chunk, 2)
	if len(req.Tools) == 1 && req.Tools[0].Name == prompts.QuickLookTool {
		ch <- &llm.Chunk{Type: llm.ChunkToolCall, ToolCall: &llm.ToolCall{ID: "q1", Name: prompts.QuickLookTool, Params: throttleSummary}}
		ch <- &llm.Chunk{Type: llm.ChunkDone, FinishReason: llm.FinishToolCalls, Usage: &llm.Usage{InputTokens: 1, OutputTokens: 1}}
	} else {
		ch <- &llm.Chunk{Type: llm.ChunkText, Content: "写了一段文字"}
		ch <- &llm.Chunk{Type: llm.ChunkDone, Usage: &llm.Usage{InputTokens: 1, OutputTokens: 1}}
	}
	close(ch)
	return ch, nil
}

func (c *routeFakeClient) Close() error { return nil }

func routeCallsTo(model string) int {
	routeCalls.Lock()
	defer routeCalls.Unlock()
	return routeCalls.byModel[model]
}

func routeCallsTotal() int {
	routeCalls.Lock()
	defer routeCalls.Unlock()
	n := 0
	for _, c := range routeCalls.byModel {
		n += c
	}
	return n
}

// routedProviders 主提供商（持有后台分析与深度分析）与两个备用提供商（不持有用途）
type routedProviders struct{ primary, bgFallback, anFallback int64 }

// routedAI 真的 AI 服务（与线上同一份选提供商、查额度的代码），模型换成 routeFakeProvider
func routedAI(t *testing.T, db *database.DB) (ai.AIService, routedProviders) {
	t.Helper()
	routeCalls.Lock()
	routeCalls.byModel = map[string]int{}
	routeCalls.Unlock()
	create := func(name, model string, roles ...string) int64 {
		p := &database.AIProvider{Name: name, Model: model, Roles: roles}
		if err := database.AddModelWithKey(context.Background(), db, &database.AIKey{Provider: routeFakeProvider}, p); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	ids := routedProviders{
		primary:    create("主", "primary", ai.RoleBackground, ai.RoleAnalysis),
		bgFallback: create("备用-后台", "bg-fallback"),
		anFallback: create("备用-分析", "an-fallback"),
	}
	return ai.NewService(ai.ServiceConfig{}, db.AIProvider, db.AIModel, db.AIRoleBudget, db.AIConversation, db.AIMessage), ids
}

// 主额度用完、配了备用提供商：自动调查照常（后台分析与随后的深度分析都用各自的备用），不记额度用完
func TestAutoInvestigation_UsesFallbackWhenPrimaryBudgetExhausted(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-fb")
	svc, ids := routedAI(t, db)
	putBudget(t, db, &database.AIRoleBudget{Role: "background", DailyCallLimit: 5, DailyCallsUsed: 5, AutoTriggerMinSeverity: "medium", FallbackProviderID: &ids.bgFallback})
	putBudget(t, db, &database.AIRoleBudget{Role: "analysis", MonthlyOutputTokenLimit: 1000, MonthlyOutputTokensUsed: 1200, AutoTriggerMinSeverity: "high", AutoTriggerMode: "auto",
		FallbackProviderID: &ids.anFallback})

	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-fb", Severity: "high", Trigger: aiops.TriggerIncidentCreated})

	if n := len(budgetSkipsOf(t, db, "inc-fb")); n != 0 {
		t.Errorf("备用可用时不记额度用完（%d 条）", n)
	}
	reports, err := db.AIReport.ListByIncident(context.Background(), "inc-fb")
	if err != nil {
		t.Fatal(err)
	}
	var bg *database.AIReport
	for _, r := range reports {
		if r.Role == "background" {
			bg = r
		}
	}
	if bg == nil || bg.ProviderName != "备用-后台" || bg.Trigger != aiops.TriggerIncidentCreated {
		t.Fatalf("后台分析应照常做、用备用提供商：%+v", bg)
	}
	job, ok := e.AnalysisStatus("inc-fb")
	if !ok {
		t.Fatal("深度分析应照常自动发起")
	}
	if job.RequestedBy != "" {
		t.Errorf("应是自动发起的：%+v", job)
	}
	waitAnalysisDone(t, e, "inc-fb")
	if routeCallsTo("an-fallback") == 0 || routeCallsTo("primary") != 0 {
		t.Errorf("深度分析应用备用、主提供商一次不调：%v", routeCalls.byModel)
	}
}

// 主额度用完、备用不可用（没配，或配的已删除）：自动调查不调模型、记一条额度用完（写的是主额度那一项）；
// 人点的（同一个后台分析）走同一处判断，得到同一个「额度用完」
func TestAutoInvestigation_BudgetSkipWhenNoUsableFallback(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	svc, ids := routedAI(t, db)
	if err := db.AIProvider.Delete(context.Background(), ids.bgFallback); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id       string
		fallback *int64
	}{{"inc-nofb", nil}, {"inc-gone", &ids.bgFallback}} {
		casefiletest.CreateBudgetIncident(t, db, c.id)
		putBudget(t, db, &database.AIRoleBudget{Role: "background", DailyCallLimit: 5, DailyCallsUsed: 5, AutoTriggerMinSeverity: "medium", FallbackProviderID: c.fallback})
		putBudget(t, db, analysisAuto("high", "manual")) // 只看后台分析
		e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
		budgetTrigger(e, db).processSync(triggerEvent{IncidentID: c.id, Severity: "high", Trigger: aiops.TriggerIncidentCreated})
		if n := routeCallsTotal(); n != 0 {
			t.Fatalf("%s：不调模型（调了 %d 次）", c.id, n)
		}
		skips := budgetSkipsOf(t, db, c.id)
		if len(skips) != 1 || skips[0].Budget == nil || skips[0].Budget.Role != "background" || skips[0].Budget.Period != budget.PeriodDaily || skips[0].Budget.Limit != budget.LimitCalls {
			t.Fatalf("%s：应记一条主额度用完：%+v", c.id, skips)
		}

		_, err := e.Summarize(context.Background(), c.id)
		var exhausted *ai.BudgetExhaustedError
		if !errors.As(err, &exhausted) || exhausted.Role != skips[0].Budget.Role || exhausted.Period != skips[0].Budget.Period || exhausted.Limit != skips[0].Budget.Limit {
			t.Errorf("%s：人点的应得到同一个额度用完：%v / %+v", c.id, err, skips[0].Budget)
		}
	}
}
