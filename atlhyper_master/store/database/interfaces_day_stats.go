package database

import (
	"context"
	"time"
)

// DayStatsKey 一份按天的统计是哪一份、按哪一版算、由几个小时合出来的
type DayStatsKey struct {
	ClusterID string
	Part      string
	Day       time.Time // 那天 0 点（UTC）
	Scheme    int
	// SourceRows 合的那几个小时的 SourceRows 之和：哪个小时更正过、后来补上了，和就变大，要重合一次
	SourceRows int64
	// Hours 合了几个小时（只算有数的）
	Hours int
}

// DayStatsRow 一份按天的统计；Payload 是压缩过的 history.DayStats
type DayStatsRow struct {
	DayStatsKey
	Payload    []byte
	ComputedAt time.Time
}

// DayStatsRepository 按天的统计：一个集群、一份、一天一行
type DayStatsRepository interface {
	// Save 一起存下（同一行已有的覆盖）
	Save(ctx context.Context, rows []DayStatsRow) error
	// Load 一个集群的一份在 [from, to) 里的各天，从早到晚
	Load(ctx context.Context, clusterID, part string, from, to time.Time) ([]DayStatsRow, error)
	// Keys 各集群存着哪些（不带内容）
	Keys(ctx context.Context) ([]DayStatsKey, error)
	// DeleteBefore 删掉早于 before 的天
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}

// DayStatsDialect SQL 方言
type DayStatsDialect interface {
	Save(r *DayStatsRow) (query string, args []any)
	Load(clusterID, part string, from, to time.Time) (query string, args []any)
	Keys() (query string, args []any)
	DeleteBefore(before time.Time) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (DayStatsRow, error)
	ScanKey(row interface{ Scan(...any) error }) (DayStatsKey, error)
}
