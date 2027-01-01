package repository

import (
	"context"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/log"
)

// HourStatsQuery 按整点小时算统计：要哪几份、哪几段时间；Background 为真时没有人在等
type HourStatsQuery struct {
	Parts      []string
	Ranges     []command.HourRange
	Background bool
}

// HourStatsRepository 链路与日志按整点小时的统计（可以相加，长的时间范围由各小时合出来）
type HourStatsRepository interface {
	// TraceHours 链路的（Parts 见 apm.HourPart*）
	TraceHours(ctx context.Context, q HourStatsQuery) (*apm.HourStats, error)
	// LogHours 日志的（Parts 见 log.HourPart*）
	LogHours(ctx context.Context, q HourStatsQuery) (*log.HourStats, error)
}
