package atlhyper_agent_v2

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_agent_v2/config"
	"AtlHyper/atlhyper_agent_v2/repository/ch/memorytables"
	chpkg "AtlHyper/atlhyper_agent_v2/sdk/impl/clickhouse"
	"AtlHyper/common/logger"
)

// RunFromEnv 按环境变量启动 Agent，一直跑到收到停止信号；配置无效时直接退出。
// 几个程序入口（单独的 Agent、Station 的壳）跑的是同一个 Agent，都调这一个函数
func RunFromEnv(ctx context.Context) error {
	// 先读配置：日志的级别与格式也在里面
	config.LoadConfig()
	logger.Init(logger.Config{
		Level:  config.GlobalConfig.Log.Level,
		Format: config.GlobalConfig.Log.Format,
	})
	log.Info("Starting AtlHyper Station V2...")

	a, err := New()
	if err != nil {
		return fmt.Errorf("初始化失败: %w", err)
	}
	if err := a.Run(ctx); err != nil {
		return fmt.Errorf("运行错误: %w", err)
	}
	log.Info("Station 已停止")
	return nil
}

// DrainMemory 把 ClickHouse 内存里还没落盘的数据落完，在它停之前跑（见 memorytables.Drain）；没有配 ClickHouse 时什么都不做
func DrainMemory(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.ClickHouse.Endpoint == "" {
		return nil
	}
	store, err := chpkg.NewClient(cfg.ClickHouse.Endpoint, cfg.ClickHouse.Database, cfg.ClickHouse.Timeout, 0)
	if err != nil {
		return err
	}
	defer store.Close()
	return memorytables.Drain(ctx, store)
}
