package command

import (
	"context"

	"AtlHyper/atlhyper_agent_v2/querytrack"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/command"
)

// WithHourStatsQuery 按整点小时的统计（query_traces 与 query_logs 的 hour_stats 子动作）
func WithHourStatsQuery(repo repository.HourStatsRepository) Option {
	return func(s *commandService) { s.hourStatsRepo = repo }
}

// traceHours 链路按小时的统计（参数已由 Validate 校验：份数、段数与合计长度都在范围内）
func (s *commandService) traceHours(ctx context.Context, p command.HourStatsParams) (any, error) {
	if s.hourStatsRepo == nil {
		return nil, errClickHouseNotConfigured
	}
	ctx, q := hourQuery(ctx, p)
	return s.hourStatsRepo.TraceHours(ctx, q)
}

// logHours 日志按小时的条数
func (s *commandService) logHours(ctx context.Context, p command.HourStatsParams) (any, error) {
	if s.hourStatsRepo == nil {
		return nil, errClickHouseNotConfigured
	}
	ctx, q := hourQuery(ctx, p)
	return s.hourStatsRepo.LogHours(ctx, q)
}

func hourQuery(ctx context.Context, p command.HourStatsParams) (context.Context, repository.HourStatsQuery) {
	if p.Background {
		ctx = querytrack.NobodyWaiting(ctx)
	}
	return ctx, repository.HourStatsQuery{Parts: p.Parts, Ranges: p.Ranges, Background: p.Background}
}
