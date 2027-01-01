package settings

import (
	"context"

	"AtlHyper/atlhyper_master/store/database"
)

// ListAIKeys 全部模型密钥（已解密，只给服务端用；给页面的是掩码）
func (q *AdminQuery) ListAIKeys(ctx context.Context) ([]*database.AIKey, error) {
	return q.aiKeyRepo.List(ctx)
}

// GetAIKeyByID 一把模型密钥；没有时为 nil
func (q *AdminQuery) GetAIKeyByID(ctx context.Context, id int64) (*database.AIKey, error) {
	return q.aiKeyRepo.GetByID(ctx, id)
}
