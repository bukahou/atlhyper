// ai_role_budget.go 各角色的用量上限：查看、修改与用量的提示档位。

package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/store/database"
)

// ==================== Budget Handlers ====================

// BudgetsHandler 角色预算列表
// GET /api/v2/ai/budgets → 获取所有角色的预算配置
func (h *AIProviderHandler) BudgetsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	budgets, err := h.svc.ListAIRoleBudgets(ctx)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "failed to list budgets")
		return
	}
	providers, err := h.svc.ListAIProviders(ctx)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "读取 AI 提供商失败")
		return
	}
	holders := roleHolders(providers)
	budgets = budgetsInRoleOrder(budgets)

	items := make([]RoleBudgetResponse, 0, len(budgets))
	for _, b := range budgets {
		item := RoleBudgetResponse{
			Role:                       b.Role,
			DailyInputTokenLimit:       b.DailyInputTokenLimit,
			DailyOutputTokenLimit:      b.DailyOutputTokenLimit,
			DailyCallLimit:             b.DailyCallLimit,
			DailyInputTokensUsed:       b.DailyInputTokensUsed,
			DailyOutputTokensUsed:      b.DailyOutputTokensUsed,
			DailyCallsUsed:             b.DailyCallsUsed,
			DailyCacheReadTokensUsed:   b.DailyCacheReadTokensUsed,
			MonthlyInputTokenLimit:     b.MonthlyInputTokenLimit,
			MonthlyOutputTokenLimit:    b.MonthlyOutputTokenLimit,
			MonthlyCallLimit:           b.MonthlyCallLimit,
			MonthlyInputTokensUsed:     b.MonthlyInputTokensUsed,
			MonthlyOutputTokensUsed:    b.MonthlyOutputTokensUsed,
			MonthlyCallsUsed:           b.MonthlyCallsUsed,
			MonthlyCacheReadTokensUsed: b.MonthlyCacheReadTokensUsed,
			MonthlyInputTone:           usageTone(b.MonthlyInputTokensUsed, b.MonthlyInputTokenLimit),
			MonthlyOutputTone:          usageTone(b.MonthlyOutputTokensUsed, b.MonthlyOutputTokenLimit),
			AutoTriggerMinSeverity:     b.AutoTriggerMinSeverity,
			AutoTriggerMode:            b.AutoTriggerMode,
			ScheduleStartTime:          b.ScheduleStartTime,
			ScheduleEndTime:            b.ScheduleEndTime,
			FallbackProviderID:         b.FallbackProviderID,
			Provider:                   holders[b.Role],
		}
		if b.DailyResetAt != nil {
			item.DailyResetAt = b.DailyResetAt.Format(time.RFC3339)
		}
		if b.MonthlyResetAt != nil {
			item.MonthlyResetAt = b.MonthlyResetAt.Format(time.RFC3339)
		}
		items = append(items, item)
	}

	handler.WriteJSON(w, http.StatusOK, roleBudgetListResponse{Message: "获取成功", Data: items})
}

// RoleBudgetResponse 一个用途的预算：限额、已用、自动触发设置、现在持有它的模型
type RoleBudgetResponse struct {
	Role string `json:"role"`
	// 日限额
	DailyInputTokenLimit  int `json:"dailyInputTokenLimit"`
	DailyOutputTokenLimit int `json:"dailyOutputTokenLimit"`
	DailyCallLimit        int `json:"dailyCallLimit"`
	// 日消耗（输入不含读缓存；读缓存单独给，没有上限）
	DailyInputTokensUsed     int    `json:"dailyInputTokensUsed"`
	DailyOutputTokensUsed    int    `json:"dailyOutputTokensUsed"`
	DailyCallsUsed           int    `json:"dailyCallsUsed"`
	DailyCacheReadTokensUsed int    `json:"dailyCacheReadTokensUsed"`
	DailyResetAt             string `json:"dailyResetAt,omitempty"`
	// 月限额
	MonthlyInputTokenLimit  int `json:"monthlyInputTokenLimit"`
	MonthlyOutputTokenLimit int `json:"monthlyOutputTokenLimit"`
	MonthlyCallLimit        int `json:"monthlyCallLimit"`
	// 月消耗（输入不含读缓存；读缓存单独给，没有上限）
	MonthlyInputTokensUsed     int `json:"monthlyInputTokensUsed"`
	MonthlyOutputTokensUsed    int `json:"monthlyOutputTokensUsed"`
	MonthlyCallsUsed           int `json:"monthlyCallsUsed"`
	MonthlyCacheReadTokensUsed int `json:"monthlyCacheReadTokensUsed"`
	// 月用量的配色（门槛在后端）：crit / warn / 空串；上限 0 = 不限，不标
	MonthlyInputTone  string `json:"monthlyInputTone"`
	MonthlyOutputTone string `json:"monthlyOutputTone"`
	MonthlyResetAt    string `json:"monthlyResetAt,omitempty"`
	// 配置
	AutoTriggerMinSeverity string `json:"autoTriggerMinSeverity"`
	AutoTriggerMode        string `json:"autoTriggerMode"`
	ScheduleStartTime      string `json:"scheduleStartTime,omitempty"`
	ScheduleEndTime        string `json:"scheduleEndTime,omitempty"`
	FallbackProviderID     *int64 `json:"fallbackProviderId"`
	// Provider 现在持有这个用途的模型；没分配为 null
	Provider *assignedProvider `json:"provider"`
}

// 用量的提醒门槛（占月上限的比例）：到这一线页面标黄 / 标红
const (
	usageWarnRatio = 0.7
	usageCritRatio = 0.9
)

// usageTone 用量占上限的配色：crit / warn / 空串；上限 0 = 不限，不标
func usageTone(used, limit int) string {
	if limit <= 0 {
		return ""
	}
	r := float64(used) / float64(limit)
	switch {
	case r >= usageCritRatio:
		return "crit"
	case r >= usageWarnRatio:
		return "warn"
	}
	return ""
}

type roleBudgetListResponse struct {
	Message string               `json:"message"`
	Data    []RoleBudgetResponse `json:"data"`
}

// BudgetHandler 单个角色预算更新
// PUT /api/v2/ai/budgets/{role}
func (h *AIProviderHandler) BudgetHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	role := r.PathValue("role")
	if !ai.IsValidRole(role) {
		handler.WriteError(w, http.StatusBadRequest, "invalid role: "+role)
		return
	}

	var req struct {
		DailyInputTokenLimit    *int       `json:"dailyInputTokenLimit,omitempty"`
		DailyOutputTokenLimit   *int       `json:"dailyOutputTokenLimit,omitempty"`
		DailyCallLimit          *int       `json:"dailyCallLimit,omitempty"`
		MonthlyInputTokenLimit  *int       `json:"monthlyInputTokenLimit,omitempty"`
		MonthlyOutputTokenLimit *int       `json:"monthlyOutputTokenLimit,omitempty"`
		MonthlyCallLimit        *int       `json:"monthlyCallLimit,omitempty"`
		AutoTriggerMinSeverity  *string    `json:"autoTriggerMinSeverity,omitempty"`
		AutoTriggerMode         *string    `json:"autoTriggerMode,omitempty"`
		ScheduleStartTime       *string    `json:"scheduleStartTime,omitempty"`
		ScheduleEndTime         *string    `json:"scheduleEndTime,omitempty"`
		FallbackProviderID      nullableID `json:"fallbackProviderId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	for _, limit := range []*int{req.DailyInputTokenLimit, req.DailyOutputTokenLimit, req.DailyCallLimit, req.MonthlyInputTokenLimit, req.MonthlyOutputTokenLimit, req.MonthlyCallLimit} {
		if limit != nil && *limit < 0 {
			handler.WriteError(w, http.StatusBadRequest, "limits must be >= 0 (0 = unlimited)")
			return
		}
	}
	for _, hhmm := range []*string{req.ScheduleStartTime, req.ScheduleEndTime} {
		if hhmm != nil && *hhmm != "" && !isClockTime(*hhmm) {
			handler.WriteError(w, http.StatusBadRequest, "schedule time must be HH:MM")
			return
		}
	}

	// 校验 severity 值
	validSeverities := map[string]bool{"critical": true, "high": true, "medium": true, "low": true, "off": true}
	if req.AutoTriggerMinSeverity != nil && !validSeverities[*req.AutoTriggerMinSeverity] {
		handler.WriteError(w, http.StatusBadRequest, "invalid severity: "+*req.AutoTriggerMinSeverity)
		return
	}
	// 校验触发模式
	validModes := map[string]bool{"auto": true, "manual": true, "schedule": true}
	if req.AutoTriggerMode != nil && !validModes[*req.AutoTriggerMode] {
		handler.WriteError(w, http.StatusBadRequest, "invalid trigger mode: "+*req.AutoTriggerMode)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// 获取现有预算（可能不存在）
	existing, err := h.svc.ListAIRoleBudgets(ctx)
	if err != nil {
		// 读不到现有预算时不能当成「没有」：否则会用默认值整条覆盖，把没改的限额也清掉
		handler.WriteInternalError(w, "读取角色预算失败", err)
		return
	}
	var budget *database.AIRoleBudget
	for _, b := range existing {
		if b.Role == role {
			budget = b
			break
		}
	}
	if budget == nil {
		budget = &database.AIRoleBudget{
			Role:                   role,
			AutoTriggerMinSeverity: "critical",
		}
	}

	// 应用更新
	if req.DailyInputTokenLimit != nil {
		budget.DailyInputTokenLimit = *req.DailyInputTokenLimit
	}
	if req.DailyOutputTokenLimit != nil {
		budget.DailyOutputTokenLimit = *req.DailyOutputTokenLimit
	}
	if req.DailyCallLimit != nil {
		budget.DailyCallLimit = *req.DailyCallLimit
	}
	if req.MonthlyInputTokenLimit != nil {
		budget.MonthlyInputTokenLimit = *req.MonthlyInputTokenLimit
	}
	if req.MonthlyOutputTokenLimit != nil {
		budget.MonthlyOutputTokenLimit = *req.MonthlyOutputTokenLimit
	}
	if req.MonthlyCallLimit != nil {
		budget.MonthlyCallLimit = *req.MonthlyCallLimit
	}
	if req.AutoTriggerMinSeverity != nil {
		budget.AutoTriggerMinSeverity = *req.AutoTriggerMinSeverity
	}
	if req.AutoTriggerMode != nil {
		budget.AutoTriggerMode = *req.AutoTriggerMode
	}
	if req.ScheduleStartTime != nil {
		budget.ScheduleStartTime = *req.ScheduleStartTime
	}
	if req.ScheduleEndTime != nil {
		budget.ScheduleEndTime = *req.ScheduleEndTime
	}
	if req.FallbackProviderID.Set {
		budget.FallbackProviderID = req.FallbackProviderID.Value
	}
	budget.UpdatedAt = time.Now()

	if err := h.svc.UpdateAIRoleBudget(ctx, budget); err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "failed to update budget")
		return
	}

	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "预算配置已更新",
		"role":    role,
	})
}
