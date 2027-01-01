package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

type aiContractSvc struct {
	service.Service
	providers []*database.AIProvider
	budgets   []*database.AIRoleBudget
}

func (s *aiContractSvc) ListAIProviders(context.Context) ([]*database.AIProvider, error) {
	return s.providers, nil
}
func (s *aiContractSvc) ListAIModels(context.Context) ([]*database.AIProviderModel, error) {
	return []*database.AIProviderModel{{Provider: "anthropic", Model: "claude-haiku"}}, nil
}
func (s *aiContractSvc) ListAIKeys(context.Context) ([]*database.AIKey, error) {
	return []*database.AIKey{{ID: 5, Name: "工作用", Provider: "anthropic", APIKey: "sk-placeholder-not-real-0000", BaseURL: "https://api.example.com"}}, nil
}
func (s *aiContractSvc) GetAIKeyByID(context.Context, int64) (*database.AIKey, error) {
	return &database.AIKey{ID: 5, Provider: "anthropic"}, nil
}
func (s *aiContractSvc) CreateAIProvider(_ context.Context, p *database.AIProvider) error {
	p.ID = 2
	return nil
}
func (s *aiContractSvc) ListAIRoleBudgets(context.Context) ([]*database.AIRoleBudget, error) {
	return s.budgets, nil
}

// 模型清单、新建模型、AI 设置、预算的响应与规格一致
func TestAISettingsEndpoints_MatchSpec(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	fallback := int64(1)
	svc := &aiContractSvc{
		providers: []*database.AIProvider{{
			ID: 1, Name: "主力", KeyID: 5, Provider: "anthropic", APIKey: "sk-placeholder-not-real-0000", Model: "claude-haiku",
			BaseURL: "https://api.example.com", Description: "说明", Roles: []string{ai.RoleChat, ai.RoleBackground},
			ContextWindowOverride: 0, TotalRequests: 3, TotalTokens: 1200, TotalCost: 0.01, LastUsedAt: &at,
			LastError: "限流", LastErrorAt: &at, Status: "error", CreatedAt: at, UpdatedAt: at,
		}},
		budgets: []*database.AIRoleBudget{{
			Role: ai.RoleAnalysis, DailyCallLimit: 10, MonthlyCallLimit: 100, DailyResetAt: &at, MonthlyResetAt: &at,
			AutoTriggerMinSeverity: "high", AutoTriggerMode: "schedule", ScheduleStartTime: "09:00", ScheduleEndTime: "18:00",
			FallbackProviderID: &fallback,
		}},
	}
	svc.providers[0].Roles = append(svc.providers[0].Roles, ai.RoleAnalysis)
	h := NewAIProviderHandler(svc)

	call := func(handle http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handle(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	for _, c := range []struct {
		method, path, body string
		handle             http.HandlerFunc
		status             int
		full               bool
	}{
		{http.MethodGet, "/api/v2/ai/providers", "", h.ProvidersHandler, 200, true},
		{http.MethodGet, "/api/v2/ai/budgets", "", h.BudgetsHandler, 200, true},
		{http.MethodPost, "/api/v2/ai/providers", `{"name":"备用","keyId":5,"model":"llama3"}`, h.ProvidersHandler, 201, false},
	} {
		rec := call(c.handle, c.method, c.path, c.body)
		if rec.Code != c.status {
			t.Errorf("%s %s：%d %s", c.method, c.path, rec.Code, rec.Body)
			continue
		}
		if c.full {
			contract.AssertResponse(t, c.method, c.path, c.status, rec.Body.Bytes())
		} else {
			contract.AssertValid(t, c.method, c.path, c.status, rec.Body.Bytes())
		}
	}
}

// 规格里的提供商枚举与登记的各家、用途枚举与代码里的清单一致
func TestAISpecEnums_MatchCode(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	enumOf := func(schema, prop string) []string {
		var out []string
		for _, v := range spec.Components.Schemas[schema].Value.Properties[prop].Value.Enum {
			out = append(out, v.(string))
		}
		slices.Sort(out)
		return out
	}
	sorted := func(in []string) []string {
		out := slices.Clone(in)
		slices.Sort(out)
		return out
	}
	if got, want := enumOf("AIProvider", "provider"), sorted(vendorIDs()); !slices.Equal(got, want) {
		t.Errorf("提供商：规格 %v，代码 %v", got, want)
	}
	for _, schema := range []string{"AIProviderModelInfo", "AIKey", "AIKeyCreateRequest", "AIKeyUpdateRequest"} {
		if got, want := enumOf(schema, "provider"), sorted(vendorIDs()); !slices.Equal(got, want) {
			t.Errorf("%s 的提供商：规格 %v，代码 %v", schema, got, want)
		}
	}
	if got, want := enumOf("AIProviderListResponse", "defaultProvider"), sorted(vendorIDs()); !slices.Equal(got, want) {
		t.Errorf("默认厂商：规格 %v，代码 %v", got, want)
	}
	if got, want := enumOf("AIProviderModelInfo", "keyRequirement"), sorted([]string{string(llm.KeyRequired), string(llm.KeyClusterIdentity), string(llm.KeySelfHosted)}); !slices.Equal(got, want) {
		t.Errorf("密钥要求：规格 %v，代码 %v", got, want)
	}
	if got, want := enumOf("AIRoleBudget", "role"), sorted(ai.ValidRoles); !slices.Equal(got, want) {
		t.Errorf("用途：规格 %v，代码 %v", got, want)
	}
}
