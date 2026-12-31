package command

import (
	"context"
	"time"

	"AtlHyper/model_v3/command"
)

// middlewareHistory 一套数据库、缓存各实例的曲线
func (s *commandService) middlewareHistory(ctx context.Context, p command.QueryMetricsParams) (any, error) {
	if s.middlewareHistoryRepo == nil {
		return nil, errClickHouseNotConfigured
	}
	from, to := p.Range(time.Now(), 24*time.Hour)
	return s.middlewareHistoryRepo.MiddlewareHistory(ctx, p.Namespace, p.Pods, from, to)
}
