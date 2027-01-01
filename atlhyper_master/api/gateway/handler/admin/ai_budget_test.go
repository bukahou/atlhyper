package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/store/database"
)

// stubBudgetSvc 只记住保存过的预算
type stubBudgetSvc struct {
	service.Service
	budgets []*database.AIRoleBudget
	saved   *database.AIRoleBudget
}

func (s *stubBudgetSvc) ListAIRoleBudgets(context.Context) ([]*database.AIRoleBudget, error) {
	return s.budgets, nil
}

func (s *stubBudgetSvc) UpdateAIRoleBudget(_ context.Context, b *database.AIRoleBudget) error {
	s.saved = b
	return nil
}

func budgetWithFallback(id int64) *stubBudgetSvc {
	return &stubBudgetSvc{budgets: []*database.AIRoleBudget{{Role: "analysis", AutoTriggerMinSeverity: "high", FallbackProviderID: &id}}}
}

// 降级模型三种写法：不写 = 不变；null = 清除；数字 = 换成它
func TestUpdateBudget_FallbackProviderTriState(t *testing.T) {
	cases := []struct {
		name string
		body string
		want *int64
	}{
		{"不写保持不变", `{"dailyCallLimit":10}`, ptrInt64(7)},
		{"null 清除", `{"fallbackProviderId":null}`, nil},
		{"数字替换", `{"fallbackProviderId":9}`, ptrInt64(9)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := budgetWithFallback(7)
			rec := postJSON(t, NewAIProviderHandler(svc).BudgetHandler, http.MethodPut, "/api/v2/ai/budgets/analysis", c.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			got := svc.saved.FallbackProviderID
			switch {
			case c.want == nil && got != nil:
				t.Errorf("fallback = %d, want 清除", *got)
			case c.want != nil && (got == nil || *got != *c.want):
				t.Errorf("fallback = %v, want %d", got, *c.want)
			}
		})
	}
}

// 上限不能是负数（0 = 不限）；字段类型写错也拒绝
func TestUpdateBudget_RejectsInvalidLimits(t *testing.T) {
	for _, body := range []string{`{"dailyCallLimit":-1}`, `{"monthlyInputTokenLimit":-5}`, `{"fallbackProviderId":"x"}`, `{"scheduleStartTime":"25:00"}`} {
		svc := budgetWithFallback(7)
		rec := postJSON(t, NewAIProviderHandler(svc).BudgetHandler, http.MethodPut, "/api/v2/ai/budgets/analysis", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", body, rec.Code)
		}
		if svc.saved != nil {
			t.Errorf("%s: 不应保存", body)
		}
	}
}

func ptrInt64(v int64) *int64 { return &v }

func (s *stubBudgetSvc) ListAIProviders(context.Context) ([]*database.AIProvider, error) {
	return []*database.AIProvider{
		{ID: 3, Name: "主力", Model: "model-a", Roles: []string{"chat", "analysis"}},
		{ID: 4, Name: "备用", Model: "model-b"},
	}, nil
}

// 预算列表每行带上分配到的模型（没分配为 null），按固定的用途顺序排列
func TestListBudgets_CarriesAssignedProviderInRoleOrder(t *testing.T) {
	svc := &stubBudgetSvc{budgets: []*database.AIRoleBudget{{Role: "background"}, {Role: "analysis"}, {Role: "chat"}}}
	rec := postJSON(t, NewAIProviderHandler(svc).BudgetsHandler, http.MethodGet, "/api/v2/ai/budgets", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var resp struct {
		Data []struct {
			Role     string `json:"role"`
			Provider *struct {
				ID    int64  `json:"id"`
				Name  string `json:"name"`
				Model string `json:"model"`
			} `json:"provider"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, row := range resp.Data {
		order = append(order, row.Role)
	}
	if strings.Join(order, ",") != "background,chat,analysis" {
		t.Errorf("order = %v", order)
	}
	for _, row := range resp.Data {
		switch row.Role {
		case "background":
			if row.Provider != nil {
				t.Errorf("background 未分配，应为 null")
			}
		default:
			if row.Provider == nil || row.Provider.ID != 3 || row.Provider.Model != "model-a" {
				t.Errorf("%s provider = %+v", row.Role, row.Provider)
			}
		}
	}
	if !strings.Contains(rec.Body.String(), `"provider":null`) {
		t.Errorf("未分配时应显式返回 null: %s", rec.Body.String())
	}
}

type failingBudgetList struct{ stubBudgetSvc }

func (s *failingBudgetList) ListAIRoleBudgets(context.Context) ([]*database.AIRoleBudget, error) {
	return nil, errors.New("db down")
}

// 读不到现有预算时报错，不用默认值整条覆盖
func TestUpdateBudget_ListFailureDoesNotOverwrite(t *testing.T) {
	svc := &failingBudgetList{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v2/ai/budgets/analysis", strings.NewReader(`{"dailyCallLimit":5}`))
	req.SetPathValue("role", "analysis")
	NewAIProviderHandler(svc).BudgetHandler(rec, req)
	if rec.Code != http.StatusInternalServerError || svc.saved != nil {
		t.Errorf("status = %d saved=%v，want 500 且没写库", rec.Code, svc.saved)
	}
}

// 用量配色的门槛只在后端：≥ 90% crit、≥ 70% warn，不限的不标
func TestUsageTone(t *testing.T) {
	for _, c := range []struct {
		used, limit int
		want        string
	}{{95, 100, "crit"}, {90, 100, "crit"}, {70, 100, "warn"}, {69, 100, ""}, {500, 0, ""}} {
		if got := usageTone(c.used, c.limit); got != c.want {
			t.Errorf("%d/%d：%q", c.used, c.limit, got)
		}
	}
}

// 读缓存的日 / 月用量单独给出（不计入输入用量、没有上限）
func TestListBudgets_CacheReadSeparate(t *testing.T) {
	svc := &stubBudgetSvc{budgets: []*database.AIRoleBudget{{Role: "chat", MonthlyInputTokensUsed: 200, DailyCacheReadTokensUsed: 700, MonthlyCacheReadTokensUsed: 9000}}}
	rec := postJSON(t, NewAIProviderHandler(svc).BudgetsHandler, http.MethodGet, "/api/v2/ai/budgets", "")
	var resp struct {
		Data []struct {
			MonthlyInputTokensUsed     int `json:"monthlyInputTokensUsed"`
			DailyCacheReadTokensUsed   int `json:"dailyCacheReadTokensUsed"`
			MonthlyCacheReadTokensUsed int `json:"monthlyCacheReadTokensUsed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || len(resp.Data) != 1 {
		t.Fatalf("%v %s", err, rec.Body.String())
	}
	if d := resp.Data[0]; d.MonthlyInputTokensUsed != 200 || d.DailyCacheReadTokensUsed != 700 || d.MonthlyCacheReadTokensUsed != 9000 {
		t.Errorf("读缓存：%+v", d)
	}
}
