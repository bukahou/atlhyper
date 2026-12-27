// atlhyper_master_v2/database/sync.go
// 配置同步服务
// 启动时将 config 中的配置同步到数据库
package database

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/config"
)

// SeedAIProvider 从环境变量种子配置初始化 AI Provider
// 仅在 ai_providers 表无数据且 seed.Provider 非空时执行
// 用于部署时通过环境变量自动配置 Ollama 等本地 AI 服务
func SeedAIProvider(ctx context.Context, db *DB, seed *config.AISeed) error {
	if seed.Provider == "" {
		return nil
	}

	providers, err := db.AIProvider.List(ctx)
	if err != nil {
		return fmt.Errorf("读取 AI 提供商: %w", err)
	}
	if len(providers) > 0 {
		log.Info("AI Provider 表已有数据，跳过种子初始化")
		return nil
	}

	name := seed.Name
	if name == "" {
		name = seed.Provider + " (seed)"
	}

	now := time.Now()
	key := &AIKey{Provider: seed.Provider, APIKey: seed.APIKey, BaseURL: seed.BaseURL, CreatedAt: now, UpdatedAt: now}
	newProvider := &AIProvider{
		Name:        name,
		Model:       seed.Model,
		Description: "环境变量种子配置自动创建",
		Status:      AIProviderStatusUnknown,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := AddModelWithKey(ctx, db, key, newProvider); err != nil {
		return fmt.Errorf("创建种子 AI Provider 失败: %w", err)
	}

	log.Info("AI Provider 种子初始化完成",
		"provider", seed.Provider,
		"model", seed.Model,
		"baseURL", seed.BaseURL,
	)
	return nil
}
