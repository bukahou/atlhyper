package database

import (
	"context"
	"time"
)

// ProbeTarget 一个对外域名的外部探测配置
type ProbeTarget struct {
	ClusterID       string
	Host            string
	Path            string
	Expect          string
	IntervalSeconds int
	FailAfter       int
	UpdatedBy       string
	UpdatedAt       time.Time
}

// ProbeTargetRepository 外部探测配置；没有记录的域名用默认值
type ProbeTargetRepository interface {
	List(ctx context.Context, clusterID string) ([]*ProbeTarget, error)
	Upsert(ctx context.Context, t *ProbeTarget) error
}

// ProbeTargetDialect SQL 方言
type ProbeTargetDialect interface {
	SelectByCluster(clusterID string) (query string, args []any)
	Upsert(t *ProbeTarget) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (*ProbeTarget, error)
}
