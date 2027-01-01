package gateway

import (
	"AtlHyper/atlhyper_master/api/gateway/handler/admin"
)

// registerAIModelWrites 模型密钥、接入的模型、它们的用途与预算的写入（读走 GET /api/v2/ai/providers 整份）
func (r *Router) registerAIModelWrites(h *admin.AIProviderHandler) {
	r.routeAudited(mPost, pAISettingsWrite, "/api/v2/ai/keys", "create", "ai_key", h.AIKeysHandler)
	r.routeAudited(mPut, pAISettingsWrite, "/api/v2/ai/keys/{id}", "update", "ai_key", h.AIKeyHandler)
	r.routeAudited(mDelete, pAISettingsWrite, "/api/v2/ai/keys/{id}", "delete", "ai_key", h.AIKeyHandler)
	r.routeAudited(mPost, pAISettingsWrite, "/api/v2/ai/providers", "create", "ai_provider", h.ProvidersHandler)
	r.routeAudited(mPut, pAISettingsWrite, "/api/v2/ai/providers/{id}", "update", "ai_provider", h.ProviderHandler)
	r.routeAudited(mDelete, pAISettingsWrite, "/api/v2/ai/providers/{id}", "delete", "ai_provider", h.ProviderHandler)
	r.routeAudited(mPut, pAISettingsWrite, "/api/v2/ai/providers/{id}/roles", "update", "ai_provider", h.ProviderRolesHandler)
	r.routeAudited(mPut, pAISettingsWrite, "/api/v2/ai/budgets/{role}", "update", "ai_budget", h.BudgetHandler)
}
