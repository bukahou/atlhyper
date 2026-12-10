package database

import (
	"context"
	"time"
)

// NotifyDetectorRepository 系统自带检测的开关；没有记录的项 = 开着
type NotifyDetectorRepository interface {
	// List 有记录的各项：key → 开没开
	List(ctx context.Context) (map[string]bool, error)
	Set(ctx context.Context, key string, enabled bool, at time.Time) error
}

// NotifyDetectorDialect SQL 方言
type NotifyDetectorDialect interface {
	SelectAll() (query string, args []any)
	Upsert(key string, enabled bool, at time.Time) (query string, args []any)
}
