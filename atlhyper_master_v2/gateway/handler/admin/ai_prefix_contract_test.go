package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3/command"
)

type aiWriteSvc struct {
	service.Service
	provider *database.AIProvider
	others   []*database.AIProvider
	budgets  []*database.AIRoleBudget
}

func (s *aiWriteSvc) GetAIProviderByID(_ context.Context, id int64) (*database.AIProvider, error) {
	if s.provider == nil || s.provider.ID != id {
		return nil, nil
	}
	cp := *s.provider
	return &cp, nil
}
func (s *aiWriteSvc) UpdateAIProvider(_ context.Context, p *database.AIProvider) error {
	s.provider = p
	return nil
}
func (s *aiWriteSvc) DeleteAIProvider(context.Context, int64) error { return nil }
func (s *aiWriteSvc) ListAIProviders(context.Context) ([]*database.AIProvider, error) {
	return append([]*database.AIProvider{s.provider}, s.others...), nil
}
func (s *aiWriteSvc) UpdateAIProviderRoles(_ context.Context, _ int64, roles []string) error {
	s.provider.Roles = roles
	return nil
}
func (s *aiWriteSvc) ListAIRoleBudgets(context.Context) ([]*database.AIRoleBudget, error) {
	return s.budgets, nil
}
func (s *aiWriteSvc) UpdateAIRoleBudget(context.Context, *database.AIRoleBudget) error { return nil }

// 单个模型的读改删、整组设用途、改预算：经与线上相同的路由模式调用，响应与规格一致
func TestAIProviderByIDEndpoints_MatchSpec(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	svc := &aiWriteSvc{
		provider: &database.AIProvider{ID: 7, Name: "主力", Provider: "anthropic", APIKey: "sk-placeholder-not-real-0000", Model: "claude-haiku",
			Roles: []string{ai.RoleChat}, Status: "active", CreatedAt: at, UpdatedAt: at},
		others:  []*database.AIProvider{{ID: 8, Name: "备用", Provider: "ollama", Roles: []string{ai.RoleAnalysis}}},
		budgets: []*database.AIRoleBudget{{Role: ai.RoleAnalysis, AutoTriggerMinSeverity: "high", AutoTriggerMode: "auto"}},
	}
	h := NewAIProviderHandler(svc)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/ai/providers/{id}", h.ProviderHandler)
	mux.HandleFunc("PUT /api/v2/ai/providers/{id}", h.ProviderHandler)
	mux.HandleFunc("PATCH /api/v2/ai/providers/{id}", h.ProviderHandler)
	mux.HandleFunc("DELETE /api/v2/ai/providers/{id}", h.ProviderHandler)
	mux.HandleFunc("PUT /api/v2/ai/providers/{id}/roles", h.ProviderRolesHandler)
	mux.HandleFunc("PUT /api/v2/ai/budgets/{role}", h.BudgetHandler)
	for _, c := range []struct {
		method, pattern, target, body string
		status                        int
	}{
		{http.MethodGet, "/api/v2/ai/providers/{id}", "/api/v2/ai/providers/7", "", 200},
		{http.MethodGet, "/api/v2/ai/providers/{id}", "/api/v2/ai/providers/abc", "", 400},
		{http.MethodPut, "/api/v2/ai/providers/{id}", "/api/v2/ai/providers/7", `{"model":"claude-sonnet"}`, 200},
		{http.MethodPatch, "/api/v2/ai/providers/{id}", "/api/v2/ai/providers/7", `{"description":"改过"}`, 200},
		{http.MethodPut, "/api/v2/ai/providers/{id}/roles", "/api/v2/ai/providers/7/roles", `{"roles":["chat","background"]}`, 200},
		{http.MethodPut, "/api/v2/ai/providers/{id}/roles", "/api/v2/ai/providers/7/roles", `{"roles":["analysis"]}`, 409},
		{http.MethodPut, "/api/v2/ai/budgets/{role}", "/api/v2/ai/budgets/analysis", `{"dailyCallLimit":5,"fallbackProviderId":null}`, 200},
		{http.MethodDelete, "/api/v2/ai/providers/{id}", "/api/v2/ai/providers/7", "", 200},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(c.method, c.target, strings.NewReader(c.body)))
		if rec.Code != c.status {
			t.Errorf("%s %s：%d %s", c.method, c.target, rec.Code, rec.Body)
			continue
		}
		contract.AssertValid(t, c.method, c.pattern, c.status, rec.Body.Bytes())
	}
}

// 指令状态：带执行结论、不带输出，与规格一致
func TestCommandStatus_MatchesSpec(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	h := NewCommandHandler(&stubCommandSvc{status: &command.Status{CommandID: "c1", ClusterID: "k1", Status: "failed", CreatedAt: at, StartedAt: &at, FinishedAt: &at,
		Result: &command.Result{CommandID: "c1", Success: false, Output: secretOutput, Error: "boom", Code: command.CodeRejected, ExecTime: time.Second, ExecutedAt: at}}})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v2/commands/c1", nil)
	req.SetPathValue("id", "c1")
	h.GetStatus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/commands/{id}", http.StatusOK, rec.Body.Bytes())
}
