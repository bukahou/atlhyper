package database

import (
	"context"
	"time"
)

// ClusterWatchRepository 从什么时候开始看各个集群（第一次收到快照的时刻）
type ClusterWatchRepository interface {
	// StartedAt 没记过时为零值
	StartedAt(ctx context.Context, clusterID string) (time.Time, error)
	// Start 记下开始的时刻；已经记过的不动
	Start(ctx context.Context, clusterID string, at time.Time) error
}

// ClusterWatchDialect SQL 方言
type ClusterWatchDialect interface {
	SelectStartedAt(clusterID string) (query string, args []any)
	InsertIfAbsent(clusterID string, at time.Time) (query string, args []any)
	ParseStartedAt(stored string) (time.Time, error)
}
