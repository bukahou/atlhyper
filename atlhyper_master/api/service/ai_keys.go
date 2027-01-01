package service

import (
	"context"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// QueryAIKeys 模型密钥的读取
type QueryAIKeys interface {
	ListAIKeys(ctx context.Context) ([]*database.AIKey, error)
	GetAIKeyByID(ctx context.Context, id int64) (*database.AIKey, error) // 没有时为 nil
}

// OpsAIKeys 模型密钥的写入
type OpsAIKeys interface {
	CreateAIKey(ctx context.Context, k *database.AIKey) error
	// UpdateAIKey 改一把密钥，返回改好的。没有 → model.ErrAIKeyNotFound；去处换了而没有重新填密钥 → *model.InputProblem；
	// 刚被别人改过 → model.ErrAIKeyChanged
	UpdateAIKey(ctx context.Context, id int64, change model.AIKeyChange) (*database.AIKey, error)
	// DeleteAIKey 没有 → model.ErrAIKeyNotFound；还有模型在用 → *model.InputProblem（model.ErrAIKeyInUse）
	DeleteAIKey(ctx context.Context, id int64) error
}
