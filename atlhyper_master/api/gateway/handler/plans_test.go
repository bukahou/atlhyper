package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakePlanner struct {
	plan  *model.ActionPlan
	err   error
	actor string
}

func (f *fakePlanner) SupersedeProposals(context.Context, string, string, int64) error { return nil }
func (f *fakePlanner) ProposeProfile(context.Context, string, string, model.PlanChange, model.Phrase) (*model.ActionPlan, error) {
	return nil, nil
}
func (f *fakePlanner) ProposeForApproval(context.Context, string, string, int64, []model.InvestigationProposal) error {
	return nil
}
func (f *fakePlanner) ProposeFromReport(context.Context, string, string, int64, []model.InvestigationProposal) error {
	return nil
}
func (f *fakePlanner) Approve(_ context.Context, _ string, actor model.PlanActor) (*model.ActionPlan, error) {
	f.actor = actor.Name
	return f.plan, f.err
}
func (f *fakePlanner) Withdraw(_ context.Context, _ string, actor string) (*model.ActionPlan, error) {
	f.actor = actor
	return f.plan, f.err
}
func (f *fakePlanner) Verify(_ context.Context, _ string, actor string, req model.PlanVerifyRequest) (*model.ActionPlan, error) {
	f.actor = actor
	if _, _, err := req.StepCode(); err != nil {
		return nil, err
	}
	return f.plan, f.err
}
func (f *fakePlanner) ListUnverified(context.Context, string) ([]*model.ActionPlan, error) {
	return []*model.ActionPlan{f.plan}, f.err
}
func (f *fakePlanner) Keep(_ context.Context, _ string, actor string) (*model.ActionPlan, error) {
	f.actor = actor
	return f.plan, f.err
}
func (f *fakePlanner) CheckTarget(string, model.PlanChange) (model.ChangeTargetCheck, error) {
	return model.ChangeTargetCheck{}, nil
}
func (f *fakePlanner) Get(context.Context, string) (*model.ActionPlan, error) { return f.plan, f.err }
func (f *fakePlanner) ListPlans(context.Context, string, string, int) (*model.PlanListing, error) {
	left := *f.plan
	left.ID, left.IncidentID, left.Status = "plan-left", "inc-0", model.PlanFailed
	return &model.PlanListing{Plans: []*model.ActionPlan{f.plan, capturePlan()}, FinishedOmitted: 3, Leftover: []*model.ActionPlan{&left}}, f.err
}
func (f *fakePlanner) HasProposed(context.Context, string, string) (bool, error) { return false, nil }
func (f *fakePlanner) OpenByTarget(context.Context, string, string) (map[string]string, error) {
	return nil, nil
}
func (f *fakePlanner) ListSourcePlans(context.Context, string, string, int) (*model.PlanListing, error) {
	return nil, nil
}

func fullPlan() *model.ActionPlan {
	three := int32(3)
	c := model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "postgres",
		Replicas: &three, Image: "postgres:16", Requests: map[string]string{"cpu": "1"}, Limits: map[string]string{"memory": "1Gi"}}
	before := c
	return &model.ActionPlan{ID: "plan-1", ClusterID: "c1", IncidentID: "inc-1", Source: "investigation", ReportID: 7, Title: "调大内存", Rationale: "估算",
		Change: c, Before: &before, Criteria: []model.PlanCriterion{
			{Metric: model.CriterionAvailable, EntityKey: "data/deployment/db", Op: "gte", Value: 1, Source: model.CriterionSourceDefault},
			{Metric: model.CriterionServiceP99, EntityKey: "data/service/db-api", Op: "lte", Value: 260, Source: model.CriterionSourceIncident, Service: "db-api", Baseline: 200, MinSamples: 30},
		},
		WatchSeconds: 600, WatchFrom: model.WatchFromRolloutDone, Reversible: true, Status: model.PlanWatching, CreatedAt: "2026-12-01T05:00:00Z", UpdatedAt: "2026-12-01T05:01:00Z",
		ApprovedBy: "alice", ApprovedAt: "2026-12-01T05:01:00Z",
		Argo: &model.PlanArgo{App: "argocd/data-dev", PolicyKnown: true, AutoSync: true, SelfHeal: true, Blocked: true,
			GitEdits: []model.PlanGitEdit{{Field: "spec.template.spec.containers[name=postgres].resources.limits.memory", Value: "1Gi"}},
			RepoURL:  "https://git.example.com/infra.git", Path: "apps/data/dev"},
		HPA:              &model.PlanHPA{Name: "db-hpa", MinReplicas: 2, MaxReplicas: 8, CurrentReplicas: 3, DesiredReplicas: 3},
		RepositoryChange: &model.PlanRepositoryChange{From: "docker.io/library/postgres", To: "ghcr.io/example/postgres"},
		Impact: &model.PlanImpact{Recreate: 3, PodCPUMilli: 1000, PodMemoryBytes: 1 << 30, Need: 1, Fits: model.FitsNo,
			Room:     []model.PlanNodeRoom{{Node: "n1", CPUFreeMilli: 500, MemoryFreeBytes: 1 << 29, Fits: 0}},
			Short:    []string{"n1"},
			Warnings: []model.Phrase{model.NewPhrase(model.PlanLimitBelowRequest, map[string]any{"key": "memory", "request": "2Gi", "limit": "1Gi"})}},
		Steps: []model.PlanStep{{At: "2026-12-01T05:01:00Z", Status: model.PlanWatching, Actor: "atlhyper", CommandID: "cmd-1", Code: "criteria_met", TakenOver: &model.PlanTakenOver{Kind: model.PlanTakenByWriter, By: "kubectl-edit", At: "2026-12-01T05:01:00Z"},
			Unmet: []model.PlanCriterionResult{{Metric: model.CriterionServiceP99, EntityKey: "shop/service/checkout", Service: "checkout", Op: "lte", Value: 260, Actual: &slowP99, Samples: 500, Outcome: model.PlanUnmetNotMet}}}},
		Evidence:           []model.PlanEvidence{{Key: "oom-kill", Statement: "内存超限", Basis: "最近 1 小时重启 3 次", EntityKey: "data/deployment/db"}},
		PreviousUnverified: []model.PlanUnverified{{PlanID: "plan-old", IncidentID: "inc-0", Source: model.PlanSourceInvestigation, EndedAt: "2026-12-01T00:00:00Z", Reason: model.PlanVerifyResultUnknown}},
		Gaps:               []model.PlanNeedGap{{Need: model.PlanNeedLatestReport, Unverified: true}}, // 只核对形状（待批准的才有）
		ApprovalGaps:       []model.PlanNeedGap{{Need: model.PlanNeedFreshData}, {Need: model.PlanNeedEvidence, Unverified: true}}}
}

// capturePlan 抓剖析的方案（规则建的、抓到了）：契约核对覆盖理由与结果
func capturePlan() *model.ActionPlan {
	return &model.ActionPlan{ID: "plan-2", ClusterID: "c1", IncidentID: "inc-1", Source: model.PlanSourceProfileSuggestion,
		Change: model.PlanChange{Kind: model.ChangeCaptureProfile, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "checkout"},
			Service: "checkout", Pod: "checkout-7d9f-x2k8p", ProfileKind: "cpu", Seconds: 10, ServiceNamespace: strPtr("shop"), Environment: strPtr("prod")},
		Criteria: []model.PlanCriterion{}, WatchFrom: model.WatchFromExecuted, Status: model.PlanSucceeded,
		CreatedAt: "2026-12-01T05:00:00Z", UpdatedAt: "2026-12-01T05:01:00Z", ApprovedBy: "alice", ApprovedAt: "2026-12-01T05:00:30Z",
		Reason: &model.Phrase{Code: "plan.reason.slow_cpu_low", Params: map[string]any{"service": "checkout", "times": 3.2}},
		Result: &model.PlanProfileResult{ProfileID: "prof-1", CapturedAt: "2026-12-01T05:01:00Z", Kind: "cpu", Pod: "checkout-7d9f-x2k8p",
			Namespace: "shop", Service: "checkout", Environment: strPtr("prod"),
			Note: &model.ProfileNote{Code: "profile.blocked_on_db", Params: map[string]any{"count": 16}}},
		Steps:              []model.PlanStep{{At: "2026-12-01T05:01:00Z", Status: model.PlanSucceeded, Actor: "atlhyper", CommandID: "cmd-2", Code: model.PlanCodeProfileCaptured, Unmet: []model.PlanCriterionResult{}}},
		PreviousUnverified: []model.PlanUnverified{},
		Gaps:               []model.PlanNeedGap{{Need: model.PlanNeedIncidentOpen}}}
}

// captureOnly 只有抓剖析的方案才有的字段（原值里从来没有；别的方案的响应里也没有）
func captureOnly(prefix string, change bool) []string {
	out := []string{}
	fields := model.CaptureProfileFields
	for _, f := range fields {
		out = append(out, prefix+"before."+f)
		if change {
			out = append(out, prefix+"change."+f)
		}
	}
	if change {
		out = append(out, prefix+"reason.code", prefix+"reason.params", prefix+"result.profileId", prefix+"result.capturedAt", prefix+"result.kind",
			prefix+"result.pod", prefix+"result.namespace", prefix+"result.service", prefix+"result.environment", prefix+"result.note", prefix+"result.note.code", prefix+"result.note.params", prefix+"result.locked", prefix+"result.expired")
	}
	return out
}

// evidenceHidden 调用方没有查看 AI 分析的权限时，依据与标题、理由一样不给
func evidenceHidden(prefix string) []string {
	out := []string{}
	for _, f := range []string{"key", "statement", "basis", "entityKey"} {
		out = append(out, prefix+"evidence[]."+f)
	}
	return out
}

func TestPlans_Responses(t *testing.T) {
	serve := func(p *fakePlanner, method, path string) *httptest.ResponseRecorder {
		h := NewPlansHandler(p)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/plans", h.List)
		mux.HandleFunc("GET /api/v2/plans/{id}", h.Get)
		mux.HandleFunc("POST /api/v2/plans/{id}/approve", h.Approve)
		mux.HandleFunc("POST /api/v2/plans/{id}/keep", h.Keep)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec
	}
	ok := &fakePlanner{plan: fullPlan()}
	rec := serve(ok, http.MethodGet, "/api/v2/plans?cluster_id=c1&incident_id=inc-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("列表：%d %s", rec.Code, rec.Body)
	}
	// 请求没带登录主体（没有 profiles.read）：抓剖析的结论锁住，没有 note 的内容
	absent := append(captureOnly("plans[].", false), "plans[].result.note.code", "plans[].result.note.params")
	absent = append(absent, captureOnly("leftover[].", true)...) // 上一起留下的都是动过对象的，没有抓剖析的字段
	absent = append(append(absent, evidenceHidden("plans[].")...), evidenceHidden("leftover[].")...)
	contract.AssertResponse(t, http.MethodGet, "/api/v2/plans", http.StatusOK, rec.Body.Bytes(), absent...)
	if !strings.Contains(rec.Body.String(), `"note":null,"locked":true`) {
		t.Errorf("没有 profiles.read 时结论锁住：%s", rec.Body)
	}
	rec = serve(ok, http.MethodPost, "/api/v2/plans/plan-1/approve")
	if rec.Code != http.StatusOK || ok.actor != "unknown" {
		t.Fatalf("批准：%d %s actor=%q", rec.Code, rec.Body, ok.actor)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/plans/{id}/approve", http.StatusOK, rec.Body.Bytes(), append(captureOnly("", true), evidenceHidden("")...)...)

	for name, c := range map[string]struct {
		p      *fakePlanner
		method string
		path   string
		code   int
	}{
		"缺 cluster_id": {ok, http.MethodGet, "/api/v2/plans", http.StatusBadRequest},
		"没有这个方案":       {&fakePlanner{err: model.ErrPlanNotFound}, http.MethodGet, "/api/v2/plans/plan-x", http.StatusNotFound},
		"状态不对":         {&fakePlanner{err: model.ErrPlanState}, http.MethodPost, "/api/v2/plans/plan-1/keep", http.StatusConflict},
		"对象正忙":         {&fakePlanner{err: model.ErrPlanTargetBusy}, http.MethodPost, "/api/v2/plans/plan-1/approve", http.StatusConflict},
	} {
		if rec := serve(c.p, c.method, c.path); rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
	}
	// 方案功能没接上：列表为空，写操作 404
	h := NewPlansHandler(nil)
	rec = httptest.NewRecorder()
	h.List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/plans?cluster_id=c1", nil))
	if rec.Code != http.StatusOK || rec.Body.String() == "" {
		t.Errorf("没接上的列表：%d %s", rec.Code, rec.Body)
	}
}

// 方案已作废（事件关了、或过了批准期限）：批准返回 409 plan_expired；调副本数而对象归 HPA 管：409 hpa_managed；
// 集群最新快照里找不到改动的对象或容器：409 target_missing。页面按码说原因
// 待批准的方案改不回去的每一种原因都在规格的枚举里（前端按枚举认得每一种、各有一句说明）
func TestPlans_IrreversibleReasonsInSpec(t *testing.T) {
	for _, reason := range []string{model.PlanIrreversibleRestart, model.PlanIrreversibleUnset, model.PlanIrreversibleTargetMissing,
		model.PlanIrreversibleTargetUnverified, model.PlanIrreversibleReadOnly} {
		p := fullPlan()
		p.Status, p.Reversible, p.IrreversibleReason, p.ApprovedBy, p.ApprovedAt = model.PlanProposed, false, reason, "", ""
		h := NewPlansHandler(&fakePlanner{plan: p})
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/plans/{id}", h.Get)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/plans/plan-1", nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"irreversibleReason":"`+reason+`"`) {
			t.Fatalf("%s：%d %s", reason, rec.Code, rec.Body)
		}
		contract.AssertValid(t, http.MethodGet, "/api/v2/plans/{id}", http.StatusOK, rec.Body.Bytes())
	}
}

func TestPlans_ApproveExpired(t *testing.T) {
	for err, code := range map[error]string{model.ErrPlanExpired: "plan_expired", model.ErrPlanHPAManaged: "hpa_managed", model.ErrPlanTargetMissing: "target_missing", model.ErrPlanTargetReplaced: "target_replaced"} {
		h := NewPlansHandler(&fakePlanner{err: err})
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/v2/plans/{id}/approve", h.Approve)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v2/plans/plan-1/approve", nil))
		var got ViewError
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != http.StatusConflict || got.Code != ViewErrorCode(code) {
			t.Fatalf("%s：%d %s", code, rec.Code, rec.Body)
		}
		contract.AssertResponse(t, http.MethodPost, "/api/v2/plans/{id}/approve", http.StatusConflict, rec.Body.Bytes())
	}
}

// 1 级看得到谁批准的，看不到调查写的标题与理由；2 级都看得到
func TestPlans_RedactedByLevel(t *testing.T) {
	get := func(level int) map[string]any {
		h := NewPlansHandler(&fakePlanner{plan: fullPlan()})
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/plans/{id}", h.Get)
		req := httptest.NewRequest(http.MethodGet, "/api/v2/plans/plan-1", nil)
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level}))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return body
	}
	viewer := get(middleware.RoleViewer)
	if viewer["approvedBy"] != "alice" || viewer["title"] != "" || viewer["rationale"] != "" || viewer["reasonHidden"] != true {
		t.Errorf("1 级：%v %v %v %v", viewer["approvedBy"], viewer["title"], viewer["rationale"], viewer["reasonHidden"])
	}
	op := get(middleware.RoleOperator)
	if op["title"] != "调大内存" || op["reasonHidden"] != false {
		t.Errorf("2 级：%v %v", op["title"], op["reasonHidden"])
	}
}

func (f *fakePlanner) ProposeChange(_ context.Context, _, source string, c model.PlanChange, actor string) (*model.ActionPlan, error) {
	f.actor = actor
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("%w：%v", model.ErrPlanInvalid, err)
	}
	p := fullPlan() // 改动用带全字段的那份，好让契约核对覆盖每个字段
	p.Source = source
	return p, f.err
}

// 手动建方案：类型化改动，严格解码；不合格 400
func TestPlans_Create(t *testing.T) {
	serve := func(body string) *httptest.ResponseRecorder {
		h := NewPlansHandler(&fakePlanner{})
		rec := httptest.NewRecorder()
		h.Create(rec, httptest.NewRequest(http.MethodPost, "/api/v2/plans", strings.NewReader(body)))
		return rec
	}
	rec := serve(`{"clusterId":"c1","change":{"kind":"scale","target":{"kind":"Deployment","namespace":"shop-dev","name":"plan-sandbox"},"replicas":2}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("建：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/plans", http.StatusCreated, rec.Body.Bytes(), captureOnly("", true)...)
	// 抓剖析只由规则建：手动建 400
	if rec := serve(`{"clusterId":"c1","change":{"kind":"capture_profile","target":{"kind":"Deployment","namespace":"shop","name":"checkout"},"service":"checkout","profileKind":"goroutine"}}`); rec.Code != http.StatusBadRequest {
		t.Errorf("手动建抓剖析：%d %s", rec.Code, rec.Body)
	}
	for name, body := range map[string]string{
		"多出字段":   `{"clusterId":"c1","change":{"kind":"scale","target":{"kind":"Deployment","namespace":"a","name":"b"},"replicas":2},"x":1}`,
		"缺集群":    `{"change":{"kind":"scale","target":{"kind":"Deployment","namespace":"a","name":"b"},"replicas":2}}`,
		"不支持的对象": `{"clusterId":"c1","change":{"kind":"scale","target":{"kind":"DaemonSet","namespace":"a","name":"b"},"replicas":2}}`,
	} {
		if rec := serve(body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
	}
}

func strPtr(s string) *string { return &s }

// slowP99 测试数据里没达标的那条条件读到的数
var slowP99 = 2000.0

// 撤回：操作人取自登录主体；指令已被取走时 409 plan_command_taken
func TestPlansHandler_Withdraw(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
		want string
	}{{nil, http.StatusOK, ""}, {model.ErrPlanCommandTaken, http.StatusConflict, string(CodePlanCommandTaken)}, {model.ErrPlanState, http.StatusConflict, string(CodePlanState)}} {
		planner := &fakePlanner{plan: &model.ActionPlan{ID: "plan-1", Status: model.PlanWithdrawn}, err: tc.err}
		req := httptest.NewRequest(http.MethodPost, "/api/v2/plans/plan-1/withdraw", nil)
		req.SetPathValue("id", "plan-1")
		rec := httptest.NewRecorder()
		NewPlansHandler(planner).Withdraw(rec, req)
		if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) || planner.actor == "" {
			t.Errorf("%v：%d %s（操作人 %q）", tc.err, rec.Code, rec.Body, planner.actor)
		}
	}
}

// 核实：核实的人取自登录主体；内容不合格 400、现在不用核实 409；列表能只要待核实的
func TestPlansHandler_Verify(t *testing.T) {
	good := `{"outcome":"effective","note":"上限已是 1Gi"}`
	for name, tc := range map[string]struct {
		body string
		err  error
		code int
		want string
	}{
		"收下":     {good, nil, http.StatusOK, "plan-1"},
		"不用核实":   {good, model.ErrPlanNotToVerify, http.StatusConflict, string(CodePlanNotToVerify)},
		"没写那句话":  {`{"outcome":"effective","note":""}`, nil, http.StatusBadRequest, string(CodeInvalidParams)},
		"认不出的结论": {`{"outcome":"maybe","note":"x"}`, nil, http.StatusBadRequest, string(CodeInvalidParams)},
		"多出的字段":  {`{"outcome":"effective","note":"x","actor":"eve"}`, nil, http.StatusBadRequest, string(CodeInvalidParams)},
	} {
		planner := &fakePlanner{plan: &model.ActionPlan{ID: "plan-1", Status: model.PlanFailed}, err: tc.err}
		req := httptest.NewRequest(http.MethodPost, "/api/v2/plans/plan-1/verify", strings.NewReader(tc.body))
		req.SetPathValue("id", "plan-1")
		rec := httptest.NewRecorder()
		NewPlansHandler(planner).Verify(rec, req)
		if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
	}
	for query, code := range map[string]int{"needs_verification=true": http.StatusOK, "needs_verification=maybe": http.StatusBadRequest} {
		rec := httptest.NewRecorder()
		NewPlansHandler(&fakePlanner{plan: &model.ActionPlan{ID: "plan-1"}}).List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/plans?cluster_id=c1&"+query, nil))
		if rec.Code != code || (code == http.StatusOK && strings.Contains(rec.Body.String(), "plan-left")) {
			t.Errorf("%s：%d %s", query, rec.Code, rec.Body)
		}
	}
}
