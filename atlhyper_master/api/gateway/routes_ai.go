package gateway

import (
	adminHandler "AtlHyper/atlhyper_master/api/gateway/handler/admin"
	aiopsHandler "AtlHyper/atlhyper_master/api/gateway/handler/aiops"
	settingsHandler "AtlHyper/atlhyper_master/api/gateway/handler/settings"
	"AtlHyper/atlhyper_master/store/database"
)

// registerAIRoutes AI：对话、模型与预算、自动处理的档位、写作语言
func (r *Router) registerAIRoutes() {
	aiProviderH := adminHandler.NewAIProviderHandler(r.service)
	// AI 对话（SSE 流式响应的 WriteTimeout 在 handler 内处理；删除会话另有自己的权限）
	if r.aiService != nil {
		aiH := aiopsHandler.NewAIHandler(r.aiService, r.conversationRetention)
		r.route(mGet, pAIChat, "/api/v2/ai/conversations", aiH.Conversations)
		r.route(mPost, pAIChat, "/api/v2/ai/conversations", aiH.Conversations)
		r.route(mGet, pAIChat, "/api/v2/ai/conversations/{id}/messages", aiH.ConversationMessages)
		r.routeAudited(mDelete, pAIConversationDelete, "/api/v2/ai/conversations/{id}", "delete", "ai_conversation", aiH.DeleteConversation)
		r.route(mPost, pAIChat, "/api/v2/ai/chat", aiH.Chat)
	}
	r.route(mGet, pAISettingsRead, "/api/v2/ai/providers", aiProviderH.ProvidersHandler)
	r.route(mGet, pAISettingsRead, "/api/v2/ai/budgets", aiProviderH.BudgetsHandler)
	autonomyH := settingsHandler.NewAutonomyHandler(r.autonomy)
	r.route(mGet, pAISettingsRead, "/api/v2/ai/autonomy", autonomyH.Get)
	writingH := settingsHandler.NewWritingLanguageHandler(r.writing)
	r.route(mGet, pAISettingsRead, "/api/v2/ai/writing-language", writingH.Get)
	r.registerAIModelWrites(aiProviderH)
	r.routeAudited(mPut, pAISettingsWrite, "/api/v2/ai/autonomy", "update", database.AuditResourceAIAutonomy, autonomyH.Put)
	r.routeAudited(mPut, pAISettingsWrite, "/api/v2/ai/writing-language", "update", database.AuditResourceAIWritingLanguage, writingH.Put)
}
