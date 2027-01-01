package repository

import (
	"context"
	"time"

	"AtlHyper/model_v3/cluster"
)

// EnvironmentRepository 看这个集群是什么样（版本、装着哪几种入口、API server 上有哪几组接口）。
// 一样读不到只少那一样，记在 Unread 里；CheckedAt 由调用方填
type EnvironmentRepository interface {
	ReadEnvironment(ctx context.Context) cluster.Environment
}

// StoredDataRepository 库里的数据从哪来、占多少
type StoredDataRepository interface {
	// LogSources 最近 window 里收到容器日志的工作负载，与它们自己用 OpenTelemetry 发来的条数；没有时为空切片
	LogSources(ctx context.Context, window time.Duration) ([]cluster.LogSource, error)
	StoreUsage(ctx context.Context) (*cluster.StoreUsage, error)
	// IngressScrapes 最近 window 里采集器从各种入口抓得怎么样；一种都没有找到时为空切片
	IngressScrapes(ctx context.Context, window time.Duration) ([]cluster.IngressScrape, error)
}
