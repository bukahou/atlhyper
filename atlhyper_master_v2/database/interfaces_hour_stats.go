package database

import (
	"context"
	"time"
)

// HourStatsKey 一份按整点小时算好的统计是哪一份、按哪一版取法、照多少行算的
type HourStatsKey struct {
	ClusterID string
	Part      string
	Hour      time.Time // 整点
	Scheme    int
	// SourceRows 算的时候 ClickHouse 里这一小时一共多少行：与现在的不同就是有晚到的数据，要重算
	SourceRows int64
}

// HourStatsRow 一份按整点小时算好的统计；Payload 的形状由 hourstats 模块决定，空 = 这一小时没有数据
type HourStatsRow struct {
	HourStatsKey
	Payload    []byte
	ComputedAt time.Time
}

// HourStatsRepository 按整点小时算好的统计：一个集群、一份、一个整点一行
type HourStatsRepository interface {
	// Save 一起存下（同一行已有的覆盖）：几份要么都在、要么都不在
	Save(ctx context.Context, rows []HourStatsRow) error
	// Load 一个集群的一份在 [from, to) 里的各小时，从早到晚
	Load(ctx context.Context, clusterID, part string, from, to time.Time) ([]HourStatsRow, error)
	// Keys 各集群存着哪些（不带内容）
	Keys(ctx context.Context) ([]HourStatsKey, error)
	// DeleteBefore 删掉这几份里早于 before 的小时（各份留多久不一样）
	DeleteBefore(ctx context.Context, parts []string, before time.Time) (int64, error)
}

// HourStatsDialect SQL 方言
type HourStatsDialect interface {
	Save(r *HourStatsRow) (query string, args []any)
	Load(clusterID, part string, from, to time.Time) (query string, args []any)
	Keys() (query string, args []any)
	DeleteBefore(part string, before time.Time) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (HourStatsRow, error)
	ScanKey(row interface{ Scan(...any) error }) (HourStatsKey, error)
}
