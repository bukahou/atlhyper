// atlhyper_master_v2/service/operations/admin.go
// AdminService — 管理写入操作（模型与各用途的预算；模型密钥在 ai_key.go）
package operations

import (
	"context"

	"AtlHyper/atlhyper_master/store/database"
)

// AdminService 管理写入服务
type AdminService struct {
	aiKeyRepo      database.AIKeyRepository
	aiProviderRepo database.AIProviderRepository
	aiBudgetRepo   database.AIRoleBudgetRepository
}

// NewAdminService 创建 AdminService
func NewAdminService(
	aiKeyRepo database.AIKeyRepository,
	aiProviderRepo database.AIProviderRepository,
	aiBudgetRepo database.AIRoleBudgetRepository,
) *AdminService {
	return &AdminService{
		aiKeyRepo:      aiKeyRepo,
		aiProviderRepo: aiProviderRepo,
		aiBudgetRepo:   aiBudgetRepo,
	}
}

// ==================== AI Provider ====================

func (s *AdminService) CreateAIProvider(ctx context.Context, p *database.AIProvider) error {
	return s.aiProviderRepo.Create(ctx, p)
}

func (s *AdminService) UpdateAIProvider(ctx context.Context, p *database.AIProvider) error {
	return s.aiProviderRepo.Update(ctx, p)
}

func (s *AdminService) DeleteAIProvider(ctx context.Context, id int64) error {
	return s.aiProviderRepo.Delete(ctx, id)
}

func (s *AdminService) UpdateAIProviderRoles(ctx context.Context, id int64, roles []string) error {
	return s.aiProviderRepo.UpdateRoles(ctx, id, roles)
}

// ==================== AI Role Budget ====================

func (s *AdminService) UpdateAIRoleBudget(ctx context.Context, budget *database.AIRoleBudget) error {
	return s.aiBudgetRepo.Upsert(ctx, budget)
}
