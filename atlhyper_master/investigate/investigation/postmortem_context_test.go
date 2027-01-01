package investigation

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/shared/aiops"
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
	if _, err := req.Finish.Call(ctx, req.ClusterID, allowAll, []byte(good)); err != nil {
		return nil, err
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
}

type staticPlans []*model.ActionPlan

func (p staticPlans) ListPlans(context.Context, string, string, int) (*model.PlanListing, error) {
	return &model.PlanListing{Plans: p}, nil
}

const (
	sandboxOld = "shop-dev/pod/plan-sandbox-b56f49589-4lhhm"
	sandboxNew = "shop-dev/pod/plan-sandbox-5ff8866974-8w5dz"
	sandboxDep = "shop-dev/deployment/plan-sandbox"
)

// 方案链路真跑后的一起事件：库里的根因是滚动出来的新 Pod（改版前的旧数据），时间线里有方案的三步
func sandboxIncident() *mockIncidentRepo {
	t0 := time.Date(2026, 12, 4, 11, 39, 42, 0, time.UTC)
	row := func(offset time.Duration, kind, entity, detail string) *database.AIOpsIncidentTimeline {
		return &database.AIOpsIncidentTimeline{IncidentID: "inc-1", Timestamp: t0.Add(offset), EventType: kind, EntityKey: entity, Detail: detail}
	}
	return &mockIncidentRepo{
		incident: &database.AIOpsIncident{ID: "inc-1", ClusterID: "c1", State: "recovery", Severity: "critical", Subject: sandboxDep,
			RootCause: sandboxNew, PeakRisk: 0.9, StartedAt: t0, DurationS: 11000, CreatedAt: t0.Add(2 * time.Minute)},
		entities: []*database.AIOpsIncidentEntity{
			{IncidentID: "inc-1", EntityKey: sandboxNew, EntityType: "pod", RLocal: 0.85, RFinal: 0.6, Role: "root_cause"},
			{IncidentID: "inc-1", EntityKey: sandboxOld, EntityType: "pod", RLocal: 0.95, RFinal: 0.83, Role: "affected"},
		},
		signals: []*database.AIOpsIncidentSignal{
			{IncidentID: "inc-1", EntityKey: sandboxOld, Metric: "container_anomaly", FirstSeen: t0.Add(2 * time.Minute)},
			{IncidentID: "inc-1", EntityKey: sandboxNew, Metric: "is_running", FirstSeen: t0.Add(3*time.Hour + 14*time.Minute)},
		},
		timeline: []*database.AIOpsIncidentTimeline{
			row(2*time.Minute, aiops.TimelineStateChange, sandboxOld, "状态变更: healthy → warning"),
			row(2*time.Minute, aiops.TimelineAnomalyDetected, sandboxOld, "容器异常: 容器 web: CrashLoopBackOff"),
			row(7*time.Minute, aiops.TimelineStateChange, sandboxOld, "状态变更 → incident (风险 88)"),
			row(9*time.Minute, aiops.TimelineSeverityRaised, sandboxOld, "严重度升高 → critical (风险 90)"),
			row(2*time.Hour+53*time.Minute, aiops.TimelinePlanApproved, sandboxDep, `{"planId":"plan-1","change":"set_resources","actor":"alice"}`),
			row(2*time.Hour+53*time.Minute, aiops.TimelinePlanExecuted, sandboxDep, `{"planId":"plan-1","change":"set_resources"}`),
			row(3*time.Hour+3*time.Minute, aiops.TimelineRecoveryStarted, sandboxOld, "状态变更 → recovery (风险 0)"),
			row(3*time.Hour+3*time.Minute, aiops.TimelinePlanSucceeded, sandboxDep, `{"planId":"plan-1","change":"set_resources","code":"criteria_met"}`),
		},
		listed: []*database.AIOpsIncident{
			{ID: "inc-2", ClusterID: "c1", State: "incident", RootCause: "shop-dev/pod/plan-sandbox-sts-0", PeakRisk: 0.94, StartedAt: t0},
		},
	}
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
	repo := sandboxIncident()
	aiSvc := &recordingPostmortemAI{mockAIService: newMockAIService("")}
	e := NewEnricher(repo, &historyReportRepo{earlier: []*database.AIReport{{ID: 9, Role: "analysis", Findings: earlierFindings}}}, aiSvc)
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
		repo, links := linkFixture(self)
		aiSvc := &recordingPostmortemAI{mockAIService: newMockAIService("")}
		e := NewEnricher(repo, &perIncidentReports{}, aiSvc)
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
	repo := sandboxIncident()
	repo.incident.Source, repo.incident.ConditionID = database.IncidentSourceCondition, "cond-1"
	aiSvc := &recordingPostmortemAI{mockAIService: newMockAIService("")}
	e := NewEnricher(repo, &historyReportRepo{}, aiSvc)
	e.SetAnalysisToolPolicy(2, func(string) bool { return true })
	e.SetConditionTargets(fakeTargets{"cond-1": model.ConditionTargetOfError("0123456789abcdef", &model.ErrorGroupBrief{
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
	e.SetConditionTargets(fakeTargets{})
	if _, err := e.DraftPostmortem(context.Background(), "inc-1", model.PostmortemTimes{}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(aiSvc.req.UserPrompt, "告警条件已经删除") {
		t.Errorf("条件删除后要写明：%s", aiSvc.req.UserPrompt[:200])
	}
}
