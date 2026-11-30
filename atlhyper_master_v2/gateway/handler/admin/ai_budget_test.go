package admin

import (
	"context"
	"net/http"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/service"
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
