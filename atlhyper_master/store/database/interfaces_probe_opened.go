package database

import (
	"context"
	"time"
)

// ProbeOpenedRepository 每个对外域名第一次打开成功（另一张表：第一次有回应）的时刻
type ProbeOpenedRepository interface {
	// List 这个集群记过的：域名 → 时刻
	List(ctx context.Context, clusterID string) (map[string]time.Time, error)
	// Save 记下；已经记过的只往更早改
	Save(ctx context.Context, clusterID string, openedAt map[string]time.Time) error
}

// ProbeOpenedDialect SQL 方言
type ProbeOpenedDialect interface {
	SelectByCluster(clusterID string) (query string, args []any)
	Upsert(clusterID, host string, openedAt time.Time) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (host string, openedAt time.Time, err error)
}
