package database

import (
	"context"
	"time"
)

// ProbeOutside 有人确认过这个对外域名从外面打得开：从集群里面连不上（路由器不支持绕回来）时不再报
type ProbeOutside struct {
	ClusterID, Host string
	ConfirmedBy     string
	ConfirmedAt     time.Time
}

// ProbeOutsideRepository 每个域名最多一条
type ProbeOutsideRepository interface {
	// List 这个集群里确认过的：域名 → 谁、什么时候
	List(ctx context.Context, clusterID string) (map[string]*ProbeOutside, error)
	// Save 记下；又确认一次的换成新的
	Save(ctx context.Context, row *ProbeOutside) error
	Delete(ctx context.Context, clusterID, host string) error
}

// ProbeOutsideDialect SQL 方言
type ProbeOutsideDialect interface {
	SelectByCluster(clusterID string) (query string, args []any)
	Upsert(row *ProbeOutside) (query string, args []any)
	Delete(clusterID, host string) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (*ProbeOutside, error)
}
