// AIService 工厂函数
package ai

import (
	"AtlHyper/atlhyper_master/investigate/ai/budget"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	_ "AtlHyper/atlhyper_master/investigate/llm/vendors" // 登记各家模型厂商
	"AtlHyper/atlhyper_master/store/database"
)

// NewService 创建 AIService
// AI 配置（API Key、Model 等）从数据库动态获取，支持热更新
func NewService(
	cfg ServiceConfig,
	providerRepo database.AIProviderRepository,
	modelRepo database.AIProviderModelRepository,
	budgetRepo database.AIRoleBudgetRepository,
	convRepo database.AIConversationRepository,
	msgRepo database.AIMessageRepository,
) AIService {
	var budgets *budget.Ledger
	if budgetRepo != nil {
		budgets = budget.NewLedger(budgetRepo)
	}

	return &aiServiceImpl{
		providerRepo: providerRepo,
		modelRepo:    modelRepo,
		budgetRepo:   budgetRepo,
		budgets:      budgets,
		tools:        toolkit.NewRegistry(),
		convRepo:     convRepo,
		msgRepo:      msgRepo,

		region:    cfg.Region,
		newClient: llm.NewLLMClient,
	}
}
