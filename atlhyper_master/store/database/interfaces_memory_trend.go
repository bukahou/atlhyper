package database

import (
	"context"
	"time"
)

// MemoryTrendRepository 各集群各容器的内存走势（detect/aiops/memoryfill 自己的格式），每个集群一行，写入覆盖上一份
type MemoryTrendRepository interface {
	Save(ctx context.Context, clusterID string, trends []byte, at time.Time) error
	// LoadAll 全部集群的，主控启动时读一次
	LoadAll(ctx context.Context) (map[string][]byte, error)
}

// MemoryTrendDialect 内存走势的 SQL
type MemoryTrendDialect interface {
	Upsert(clusterID string, trends []byte, at time.Time) (query string, args []any)
	SelectAll() (query string, args []any)
}
