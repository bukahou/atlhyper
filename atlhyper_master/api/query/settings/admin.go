// QueryAdmin 实现 — 管理查询（审计日志、命令历史、事件历史、设置、AI Provider）
package settings

import (
	"context"

	"AtlHyper/atlhyper_master/store/database"
)

// AdminQuery 审计、指令历史、事件历史与 AI 提供商 / 模型 / 预算查询（满足 service.QueryAdmin）
type AdminQuery struct {
	eventRepo      database.ClusterEventRepository
	auditRepo      database.AuditRepository
	aiKeyRepo      database.AIKeyRepository
	aiProviderRepo database.AIProviderRepository
	aiModelRepo    database.AIProviderModelRepository
	aiBudgetRepo   database.AIRoleBudgetRepository
}

// NewAdminQuery 创建 AdminQuery
func NewAdminQuery(eventRepo database.ClusterEventRepository, auditRepo database.AuditRepository, aiKeyRepo database.AIKeyRepository, aiProviderRepo database.AIProviderRepository, aiModelRepo database.AIProviderModelRepository, aiBudgetRepo database.AIRoleBudgetRepository) *AdminQuery {
	return &AdminQuery{eventRepo: eventRepo, auditRepo: auditRepo, aiKeyRepo: aiKeyRepo, aiProviderRepo: aiProviderRepo, aiModelRepo: aiModelRepo, aiBudgetRepo: aiBudgetRepo}
}

// ==================== Audit ====================

func (q *AdminQuery) ListAuditLogs(ctx context.Context, opts database.AuditQueryOpts) ([]*database.AuditLog, error) {
	return q.auditRepo.List(ctx, opts)
}

func (q *AdminQuery) CountAuditLogs(ctx context.Context, opts database.AuditQueryOpts) (int64, error) {
	return q.auditRepo.Count(ctx, opts)
}

// ==================== Command History ====================

// ==================== Event History ====================

func (q *AdminQuery) ListEventHistory(ctx context.Context, clusterID string, opts database.EventQueryOpts) ([]*database.ClusterEvent, error) {
	return q.eventRepo.ListByCluster(ctx, clusterID, opts)
}

func (q *AdminQuery) CountEventHistory(ctx context.Context, clusterID string) (int64, error) {
	return q.eventRepo.CountByCluster(ctx, clusterID)
}

// ==================== AI Provider ====================

func (q *AdminQuery) ListAIProviders(ctx context.Context) ([]*database.AIProvider, error) {
	return q.aiProviderRepo.List(ctx)
}

func (q *AdminQuery) GetAIProviderByID(ctx context.Context, id int64) (*database.AIProvider, error) {
	return q.aiProviderRepo.GetByID(ctx, id)
}

func (q *AdminQuery) ListAIModels(ctx context.Context) ([]*database.AIProviderModel, error) {
	return q.aiModelRepo.ListAll(ctx)
}

// ==================== AI Role Budget ====================

func (q *AdminQuery) ListAIRoleBudgets(ctx context.Context) ([]*database.AIRoleBudget, error) {
	return q.aiBudgetRepo.ListAll(ctx)
}

// ==================== AI Reports ====================
