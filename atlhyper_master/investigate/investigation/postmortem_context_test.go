package investigation

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// recordingPostmortemAI 记下起草复盘时发给 Analyze 的请求，并交一份合格的稿
type recordingPostmortemAI struct {
	*mockAIService
	req *ai.AnalyzeRequest
}

func (r *recordingPostmortemAI) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	r.req = req
	good := `{"sections":{"summary":"s","impact":"i","rootCause":"r","recovery":"v","improvements":[]},"actionItems":[]}`
	if _, err := req.Finish.Call(ctx, req.ClusterID, casefiletest.AllowAll, []byte(good)); err != nil {
		return nil, err
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
}

type staticPlans []*model.ActionPlan

func (p staticPlans) ListPlans(context.Context, string, string, int) (*model.PlanListing, error) {
	return &model.PlanListing{Plans: p}, nil
}

func sandboxPlans() staticPlans {
	return staticPlans{{
		ID: "plan-1", IncidentID: "inc-1", Title: "把内存上限从 16Mi 调到 64Mi", Status: model.PlanSucceeded, ApprovedBy: "alice",
		ApprovedAt: "2026-12-04T14:32:50Z", WatchSeconds: 600,
		Change: model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop-dev", Name: "plan-sandbox"},
			Container: "web", Requests: map[string]string{"memory": "32Mi"}, Limits: map[string]string{"memory": "64Mi"}},
		Steps: []model.PlanStep{
			{At: "2026-12-04T14:32:50Z", Status: model.PlanExecuting, Actor: "alice"},
			{At: "2026-12-04T14:32:51Z", Status: model.PlanWatching, Actor: "atlhyper"},
			{At: "2026-12-04T14:42:51Z", Status: model.PlanSucceeded, Actor: "atlhyper", Code: model.PlanCodeCriteriaMet},
		},
	}}
}

// 起草复盘交给模型的上下文：方案的批准、执行、达标写成话；状态、严重度、同时段事件、调查结论都不带代码名、实体键与 JSON；
// 根因实体按源头的判断（最早出问题的旧 Pod，不是滚动出来的新 Pod）
func TestDraftPostmortem_ContextReadableWithPlans(t *testing.T) {
	repo := casefiletest.SandboxIncident()
	aiSvc := &recordingPostmortemAI{mockAIService: newMockAIService("")}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &casefiletest.HistoryReportRepo{Earlier: []*database.AIReport{{ID: 9, Role: "analysis", Findings: earlierFindings}}}}, aiSvc)
	e.SetPlanSource(sandboxPlans())
	e.SetTimeZone(time.FixedZone("JST", 9*3600))
	draft, err := e.DraftPostmortem(context.Background(), "inc-1", model.PostmortemTimes{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if draft.ReportID != 9 || draft.EvidenceAt.IsZero() {
		t.Errorf("稿要带依据：哪一份调查 %d、几点的情况 %s", draft.ReportID, draft.EvidenceAt)
	}
	prompt := aiSvc.req.UserPrompt
	for _, want := range []string{
		"升级为事件中", "严重度升到 严重", "风险回落，进入恢复观察",
		"alice 批准了方案", "开始观察", "观察期满，指标达标，改动保留",
		"Pod shop-dev/plan-sandbox-b56f49589-4lhhm（角色：根因）",
		"把内存上限从 16Mi 调到 64Mi", "请求内存改成 32Mi", "上限内存改成 64Mi", "2026-12-04T23:32:50+09:00 alice 批准",
		"根因：内存上限 16Mi 不够（把握 88%）", "还不确定：定时占内存的命令像是故意的（启动 20 秒后每 30 秒执行一次）",
		"Pod shop-dev/plan-sandbox-sts-0", "进行中",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("上下文里应有 %q", want)
		}
	}
	for _, bad := range []string{
		"→ incident", "healthy", "critical", "(风险", `"confidence"`, `"statement"`, `"planId"`, "plan_approved", "set_resources",
		"shop-dev/pod/", "shop-dev/deployment/", "| incident",
	} {
		if strings.Contains(prompt, bad) {
			t.Errorf("上下文里不该有 %q", bad)
		}
	}
}

// 复盘：系统提示词两起事件之间逐字相同（每起不同的归并关系只在消息里），且带「归并关系里的受影响事件算进影响」那一条
func TestDraftPostmortem_LinksRuleInStableSystemPrompt(t *testing.T) {
	draft := func(self string) (system, user string) {
		repo, links := casefiletest.LinkFixture(self)
		aiSvc := &recordingPostmortemAI{mockAIService: newMockAIService("")}
		e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &casefiletest.PerIncidentReports{}}, aiSvc)
		e.SetLinks(links)
		if _, err := e.DraftPostmortem(context.Background(), self, model.PostmortemTimes{}, nil); err != nil {
			t.Fatal(err)
		}
		return aiSvc.req.System(nil), aiSvc.req.UserPrompt
	}
	sysRoot, userRoot := draft("inc-root")
	sysOther, userOther := draft("inc-other")
	if sysRoot != sysOther {
		t.Error("两起事件的复盘系统提示词不同")
	}
	if !strings.Contains(sysRoot, "「归并关系」一节里列为受影响的事件：写影响时算进来，并写明是 AtlHyper 按依赖路径判定的；不要写成只是同时发生") {
		t.Error("复盘系统提示词里没有归并关系那一条")
	}
	if !strings.Contains(userRoot, prompts.LinksSection) || strings.Contains(userOther, prompts.LinksSection) {
		t.Error("归并关系应只在有关联的那一起的消息里")
	}
}

// 条件盯指纹 A 的一种错误，同一服务同一时段另有更多的错误 B：起草与调查的上下文写出 A（指纹、操作、类型）并要求先看它，不出现 B
func TestAnalysisContextHasConditionTarget(t *testing.T) {
	repo := casefiletest.SandboxIncident()
	repo.Incident.Source, repo.Incident.ConditionID = database.IncidentSourceCondition, "cond-1"
	aiSvc := &recordingPostmortemAI{mockAIService: newMockAIService("")}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &casefiletest.HistoryReportRepo{}}, aiSvc)
	e.sources.AnalysisLevel, e.sources.AnalysisAllow = 2, func(string) bool { return true }
	e.SetConditionTargets(casefiletest.FakeTargets{"cond-1": model.ConditionTargetOfError("0123456789abcdef", &model.ErrorGroupBrief{
		Fingerprint: "0123456789abcdef", Service: "checkout", Namespace: "shop", Type: "TimeoutError", Operation: "POST /api/pay"})})
	e.SetTimeZone(time.UTC)
	if _, err := e.DraftPostmortem(context.Background(), "inc-1", model.PostmortemTimes{}, nil); err != nil {
		t.Fatal(err)
	}
	prompt := aiSvc.req.UserPrompt
	for _, want := range []string{"告警条件盯的对象", "指纹 0123456789abcdef", "服务 shop/checkout", "操作 POST /api/pay", "类型 TimeoutError", "先看这一种错误本身"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("上下文里应有 %q", want)
		}
	}
	if strings.Contains(prompt, "fedcba9876543210") || strings.Contains(prompt, "query_errors") {
		t.Errorf("不出现别的错误，也不写工具名")
	}

	// 条件已删除：写明无从得知
	e.SetConditionTargets(casefiletest.FakeTargets{})
	if _, err := e.DraftPostmortem(context.Background(), "inc-1", model.PostmortemTimes{}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(aiSvc.req.UserPrompt, "告警条件已经删除") {
		t.Errorf("条件删除后要写明：%s", aiSvc.req.UserPrompt[:200])
	}
}
