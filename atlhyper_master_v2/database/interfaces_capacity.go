package database

import (
	"context"
	"time"
)

// CapacityResult 一条容量计算结果（ResultJSON 的形状由 capacity 模块决定）
type CapacityResult struct {
	ClusterID  string
	Kind       string // forecast / rightsizing
	Key        string
	ComputedAt time.Time
	ResultJSON string
}

// CapacityResultRepository 容量的计算结果
type CapacityResultRepository interface {
	Upsert(ctx context.Context, r *CapacityResult) error
	// List 某集群某一种的全部结果
	List(ctx context.Context, clusterID, kind string) ([]*CapacityResult, error)
	// Get 没有时返回 nil, nil
	Get(ctx context.Context, clusterID, kind, key string) (*CapacityResult, error)
	Delete(ctx context.Context, clusterID, kind, key string) error
}

// CapacityResultDialect SQL 方言
type CapacityResultDialect interface {
	Upsert(r *CapacityResult) (query string, args []any)
	List(clusterID, kind string) (query string, args []any)
	Get(clusterID, kind, key string) (query string, args []any)
	Delete(clusterID, kind, key string) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (*CapacityResult, error)
}
