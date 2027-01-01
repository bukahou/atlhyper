// atlhyper_master_v2/ai/role.go
// AI 角色常量、路由配置与解析
package ai

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/budget"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// 角色常量
const (
	RoleBackground = "background" // 后台分析（AIOps 事件摘要）
	RoleChat       = "chat"       // 交互对话（用户 Chat）
	RoleAnalysis   = "analysis"   // 深度分析（高危事件调查）
)

// ValidRoles 有效角色列表
var ValidRoles = []string{RoleBackground, RoleChat, RoleAnalysis}

// roleThinking 各用途要多强的思考：摘要是看着给好的证据写一段，用最低一档（快、输出少）；提问与深度分析照模型默认
var roleThinking = map[string]llm.ThinkingLevel{RoleBackground: llm.ThinkingMinimal}

// thinkingFor 这个用途的思考强度（没登记的照默认）
func thinkingFor(role string) llm.ThinkingLevel { return roleThinking[role] }

// IsValidRole 检查角色是否有效
func IsValidRole(role string) bool {
	for _, r := range ValidRoles {
		if r == role {
			return true
		}
	}
	return false
}

// RoleConfig 角色路由解析结果
type RoleConfig struct {
	llm.Config
	ContextWindow int    // 有效上下文窗口（模型默认值 or 用户覆盖值）
	ProviderID    int64  // Provider ID（用于统计）
	ProviderName  string // Provider 名称（用于日志/报告）
	Fallback      bool   // 这个用途的额度用完了，用的是它的备用提供商
}

// RoleRoute 一个用途现在调用会用哪个提供商（RouteRole 的结果）
type RoleRoute struct {
	ProviderID   int64
	ProviderName string
	Fallback     bool // 额度用完了，用的是备用提供商
}

// RouteRole 见 AIService：与 Complete / Analyze / Chat 调用时同一处判断（loadAIConfigForRole），只是不建客户端、不调用
func (s *aiServiceImpl) RouteRole(ctx context.Context, role string) (*RoleRoute, error) {
	cfg, err := s.loadAIConfigForRole(ctx, role)
	if err != nil {
		return nil, err
	}
	return &RoleRoute{ProviderID: cfg.ProviderID, ProviderName: cfg.ProviderName, Fallback: cfg.Fallback}, nil
}

// loadAIConfigForRole 按角色加载 AI 配置
// 解析优先级:
//  1. 查找持有该角色的 Provider → 检查预算 → 返回
//  2. 预算耗尽 → 使用 fallback Provider
//  3. 无角色分配 → 返回错误
func (s *aiServiceImpl) loadAIConfigForRole(ctx context.Context, role string) (*RoleConfig, error) {
	// 1. 查找持有该角色的 Provider
	providers, err := s.providerRepo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取 AI 提供商: %w", err)
	}
	for _, p := range providers {
		if !containsRole(p.Roles, role) {
			continue
		}

		// 找到了持有该角色的 Provider → 检查预算（跨日 / 跨月清零在 budget.Ledger 里）
		if s.budgets != nil {
			current, err := s.budgets.Current(ctx, role)
			if err != nil {
				return nil, err
			}
			if !budget.HasRemaining(current) {
				// 预算耗尽 → 尝试 fallback
				if current.FallbackProviderID != nil {
					fallback, err := s.providerRepo.GetByID(ctx, *current.FallbackProviderID)
					if err != nil {
						return nil, fmt.Errorf("角色 %s 的额度用完，读备用提供商: %w", role, err)
					}
					if fallback != nil {
						log.Warn("角色预算耗尽，使用降级 Provider",
							"role", role, "fallback", fallback.Name)
						cfg := s.providerToRoleConfig(ctx, fallback)
						cfg.Fallback = true
						return cfg, nil
					}
				}
				return nil, fmt.Errorf("角色 %s: %w", role, &BudgetExhaustedError{BudgetExhaustion: *budget.ExhaustionOf(current, time.Now())})
			}
		}

		return s.providerToRoleConfig(ctx, p), nil
	}

	// 3. 无角色分配 → 严格模式：返回错误
	return nil, fmt.Errorf("角色 %s: %w，请在 AI 设置中为该角色指定提供商", role, ErrRoleNotAssigned)
}

// providerToRoleConfig 将 Provider 转换为 RoleConfig
func (s *aiServiceImpl) providerToRoleConfig(ctx context.Context, p *database.AIProvider) *RoleConfig {
	cfg := &RoleConfig{
		Config: llm.Config{
			Provider: p.Provider,
			APIKey:   p.APIKey,
			Model:    p.Model,
			BaseURL:  p.BaseURL,
		},
		ProviderID:   p.ID,
		ProviderName: p.Name,
	}
	if p.Provider == "bedrock" {
		cfg.Config.Region = s.bedrockRegion // 区域是部署级配置，不随 provider 存库
	}

	// 解析有效上下文窗口
	cfg.ContextWindow = EffectiveContextWindow(ctx, p, s.modelRepo)
	return cfg
}

// EffectiveContextWindow 获取 Provider 的有效 context_window
func EffectiveContextWindow(ctx context.Context, provider *database.AIProvider, modelRepo database.AIProviderModelRepository) int {
	// 用户覆盖优先
	if provider.ContextWindowOverride > 0 {
		return provider.ContextWindowOverride
	}
	// 查模型默认值
	if modelRepo != nil {
		models, err := modelRepo.ListByProvider(ctx, provider.Provider)
		if err != nil {
			log.Warn("读模型目录失败，上下文窗口按默认值", "provider", provider.Name, "model", provider.Model, "err", err)
		}
		for _, m := range models {
			if m.Model == provider.Model && m.ContextWindow > 0 {
				return m.ContextWindow
			}
		}
	}
	return 0
}

// RecordUsage 记录 AI 调用消耗（预算扣减 + Provider 统计更新）。usage 是这次（一次提问 / 一次分析 / 一次补全）各轮合计的用量
func (s *aiServiceImpl) RecordUsage(ctx context.Context, role string, providerID int64, usage llm.Usage) {
	// 1. 扣减角色预算（日 + 月同时扣减）
	if s.budgetRepo != nil {
		if err := s.budgetRepo.IncrementUsage(ctx, role, budgetChargeOf(usage)); err != nil {
			log.Warn("扣减角色预算失败", "role", role, "err", err)
		}
	}
	// 2. 累加 Provider 统计（全部输入加输出，含读缓存）
	totalTokens := int64(usage.InputTokens + usage.OutputTokens)
	if err := s.providerRepo.IncrementUsage(ctx, providerID, 1, totalTokens, 0); err != nil {
		log.Warn("更新 Provider 统计失败", "provider", providerID, "err", err)
	}
}

// budgetChargeOf 一次用量记进角色预算的样子：通用口径的输入含读缓存，读缓存单独记、不计入输入上限
// （读缓存的单价远低于正常输入，按输入算会比实际花费早得多碰到上限）；写缓存仍算输入
func budgetChargeOf(u llm.Usage) database.AIBudgetUsage {
	return database.AIBudgetUsage{InputTokens: max(u.InputTokens-u.CacheReadInputTokens, 0), OutputTokens: u.OutputTokens, CacheReadTokens: u.CacheReadInputTokens}
}

// containsRole 检查角色列表中是否包含指定角色
func containsRole(roles []string, role string) bool {
	for _, r := range roles {
		if r == role {
			return true
		}
	}
	return false
}
