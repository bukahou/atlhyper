package ai

import (
	"context"
	"sync"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// budgetRecorder 记下每次预算记账；没有预算记录（不限额）
type budgetRecorder struct {
	database.AIRoleBudgetRepository
	mu      sync.Mutex
	charges []database.AIBudgetUsage
}

func (r *budgetRecorder) Get(context.Context, string) (*database.AIRoleBudget, error) {
	return nil, nil
}
func (r *budgetRecorder) IncrementUsage(_ context.Context, _ string, u database.AIBudgetUsage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.charges = append(r.charges, u)
	return nil
}

// 读缓存单独记：预算的输入只算新的输入与写缓存；提供商的累计 token 照旧按全部输入加输出
func TestRecordUsage_CacheReadSeparate(t *testing.T) {
	budgets, providers := &budgetRecorder{}, &usageProviderRepo{}
	s := &aiServiceImpl{providerRepo: providers, budgetRepo: budgets}
	s.RecordUsage(context.Background(), RoleChat, 1, llm.Usage{InputTokens: 1000, OutputTokens: 40, CacheReadInputTokens: 900, CacheCreationInputTokens: 50})
	if len(budgets.charges) != 1 || budgets.charges[0] != (database.AIBudgetUsage{InputTokens: 100, OutputTokens: 40, CacheReadTokens: 900}) {
		t.Errorf("预算记账：%+v", budgets.charges)
	}
	if providers.calls != 1 || providers.tokens != 1040 {
		t.Errorf("提供商累计：calls=%d tokens=%d", providers.calls, providers.tokens)
	}
}

// 对话一次提问里各轮的读缓存合起来记一次（与输入、输出同一口径）
func TestChatLoop_BudgetCountsCacheReadSeparately(t *testing.T) {
	budgets := &budgetRecorder{}
	s := &aiServiceImpl{
		providerRepo: &usageProviderRepo{},
		budgetRepo:   budgets,
		msgRepo:      &memMsgRepo{},
		convRepo:     memConvRepo{},
		tools:        toolkit.NewRegistry(),
		newClient: func(llm.Config) (llm.LLMClient, error) {
			return &scriptedLLM{rounds: [][]*llm.Chunk{{text("好"), {Type: llm.ChunkDone, Usage: &llm.Usage{InputTokens: 1200, OutputTokens: 30, CacheReadInputTokens: 1000}}}}}, nil
		},
	}
	out := make(chan *ChatChunk, 64)
	s.chatLoop(context.Background(), "c1", 7, testCaller(), nil, out, true)
	close(out)
	if len(budgets.charges) != 1 || budgets.charges[0] != (database.AIBudgetUsage{InputTokens: 200, OutputTokens: 30, CacheReadTokens: 1000}) {
		t.Errorf("预算记账：%+v", budgets.charges)
	}
}
