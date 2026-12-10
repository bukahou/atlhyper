package database

import (
	"context"
	"database/sql"
	"time"
)

// RiskPoint 集群风险分的一点（每分钟一点，分数 0–100）
type RiskPoint struct {
	At    time.Time
	Score float64
}

// AIOpsRiskHistoryRepository 集群风险分的历史
type AIOpsRiskHistoryRepository interface {
	// Record 写入一点；同一集群同一时刻已有时覆盖
	Record(ctx context.Context, clusterID string, at time.Time, score float64) error
	// ListSince 某集群 since（含）之后的点，按时间升序
	ListSince(ctx context.Context, clusterID string, since time.Time) ([]RiskPoint, error)
	// DeleteBefore 删除早于 before 的点，返回删除的行数
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}

// AIOpsRiskHistoryDialect 集群风险分历史的 SQL 方言
type AIOpsRiskHistoryDialect interface {
	Upsert(clusterID string, at time.Time, score float64) (query string, args []any)
	ListSince(clusterID string, since time.Time) (query string, args []any)
	DeleteBefore(before time.Time) (query string, args []any)
	ScanRow(rows *sql.Rows) (RiskPoint, error)
}
