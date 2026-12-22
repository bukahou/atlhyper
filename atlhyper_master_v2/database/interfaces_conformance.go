package database

import (
	"context"
	"time"
)

// ConformanceReport 一个集群最近一次的接入体检完整结果（ReportJSON 的形状由 conformance 模块决定）
type ConformanceReport struct {
	ClusterID  string
	CheckedAt  time.Time
	ReportJSON string
}

// ConformanceReportRepository 接入体检的结果：一个集群一行
type ConformanceReportRepository interface {
	// Save 存下这个集群的结果；已有的自查时刻更晚时不动
	Save(ctx context.Context, r *ConformanceReport) error
	// List 各集群存着的结果
	List(ctx context.Context) ([]*ConformanceReport, error)
}

// ConformanceReportDialect SQL 方言
type ConformanceReportDialect interface {
	Save(r *ConformanceReport) (query string, args []any)
	List() (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (*ConformanceReport, error)
}
