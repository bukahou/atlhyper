package command

import (
	"context"
	"time"

	"AtlHyper/model_v3/command"
)

// programUsage 一台节点或机器上每个程序用了多少
func (s *commandService) programUsage(ctx context.Context, p command.QueryMetricsParams) (any, error) {
	from, to := p.Range(time.Now(), time.Hour)
	return s.metricsQueryRepo.ProgramUsage(ctx, p.NodeName, from, to)
}

// nodeHistory 一台机器的几条曲线，与「谁在用」看同一段
func (s *commandService) nodeHistory(ctx context.Context, p command.QueryMetricsParams) (any, error) {
	from, to := p.Range(time.Now(), 24*time.Hour)
	return s.metricsQueryRepo.GetNodeMetricsHistory(ctx, p.NodeName, from, to)
}
