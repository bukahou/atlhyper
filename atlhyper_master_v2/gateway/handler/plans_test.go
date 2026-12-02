package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
)

type fakePlanner struct {
	plan  *model.ActionPlan
	err   error
	actor string
}

func (f *fakePlanner) ProposeFromReport(context.Context, string, string, int64, []model.InvestigationProposal) error {
	return nil
}
func (f *fakePlanner) Approve(_ context.Context, _ string, actor model.PlanActor) (*model.ActionPlan, error) {
	f.actor = actor.Name
	return f.plan, f.err
}
func (f *fakePlanner) Keep(_ context.Context, _ string, actor string) (*model.ActionPlan, error) {
	f.actor = actor
	return f.plan, f.err
}
func (f *fakePlanner) Get(context.Context, string) (*model.ActionPlan, error) { return f.plan, f.err }
func (f *fakePlanner) List(context.Context, string, string) ([]*model.ActionPlan, error) {
	return []*model.ActionPlan{f.plan}, f.err
}

func fullPlan() *model.ActionPlan {
	three := int32(3)
	c := model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "postgres",
		Replicas: &three, Image: "postgres:16", Requests: map[string]string{"cpu": "1"}, Limits: map[string]string{"memory": "1Gi"}}
	before := c
	return &model.ActionPlan{ID: "plan-1", ClusterID: "c1", IncidentID: "inc-1", Source: "investigation", ReportID: 7, Title: "调大内存", Rationale: "估算",
		Change: c, Before: &before, Criteria: []model.PlanCriterion{{Metric: model.CriterionAvailable, EntityKey: "data/deployment/db", Op: "gte", Value: 1}},
		WatchSeconds: 600, Reversible: true, Status: model.PlanWatching, CreatedAt: "2026-12-01T05:00:00Z", UpdatedAt: "2026-12-01T05:01:00Z",
		ApprovedBy: "alice", ApprovedAt: "2026-12-01T05:01:00Z",
		Steps: []model.PlanStep{{At: "2026-12-01T05:01:00Z", Status: model.PlanWatching, Actor: "atlhyper", CommandID: "cmd-1", Code: "criteria_met"}}}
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
	contract.AssertResponse(t, http.MethodGet, "/api/v2/plans", http.StatusOK, rec.Body.Bytes())
	rec = serve(ok, http.MethodPost, "/api/v2/plans/plan-1/approve")
	if rec.Code != http.StatusOK || ok.actor != "unknown" {
		t.Fatalf("批准：%d %s actor=%q", rec.Code, rec.Body, ok.actor)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/plans/{id}/approve", http.StatusOK, rec.Body.Bytes())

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
