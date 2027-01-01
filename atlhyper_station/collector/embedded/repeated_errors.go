package embedded

import (
	"context"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const sameLineEvery = time.Hour

// withoutRepeats 官方的接收器，只改日志：每一个接收器同一句话一小时只记一次。
//
// 数据库、缓存每分钟去收一次。要密码的、关着的收不到，官方的写法是每分钟记一行报错，别的日志就看不见了；
// 是要密码还是连不上，Station 自己问过，写在页面上
func withoutRepeats(official receiver.Factory) receiver.Factory {
	quieter := func(set receiver.Settings) receiver.Settings {
		set.Logger = set.Logger.WithOptions(zap.WrapCore(func(core zapcore.Core) zapcore.Core {
			return zapcore.NewSamplerWithOptions(core, sameLineEvery, 1, 0)
		}))
		return set
	}
	return receiver.NewFactory(official.Type(), official.CreateDefaultConfig,
		receiver.WithMetrics(func(ctx context.Context, set receiver.Settings, cfg component.Config, next consumer.Metrics) (receiver.Metrics, error) {
			return official.CreateMetrics(ctx, quieter(set), cfg, next)
		}, official.MetricsStability()),
		receiver.WithLogs(func(ctx context.Context, set receiver.Settings, cfg component.Config, next consumer.Logs) (receiver.Logs, error) {
			return official.CreateLogs(ctx, quieter(set), cfg, next)
		}, official.LogsStability()),
	)
}
