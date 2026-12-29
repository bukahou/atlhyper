package database

import (
	"context"
	"time"
)

// EnvironmentDismissalRepository 谁对环境体检里的哪几样说过「先不管」：总览最上面那一条不再提它们
type EnvironmentDismissalRepository interface {
	// List 这个人在这个集群里先不管的几样（按名字排）
	List(ctx context.Context, userID int64, clusterID string) ([]string, error)
	// Save 记下几样；已经记过的更新时刻
	Save(ctx context.Context, userID int64, clusterID string, items []string, at time.Time) error
}

// EnvironmentDismissalDialect SQL 方言
type EnvironmentDismissalDialect interface {
	SelectItems(userID int64, clusterID string) (query string, args []any)
	Upsert(userID int64, clusterID, item string, at time.Time) (query string, args []any)
}
