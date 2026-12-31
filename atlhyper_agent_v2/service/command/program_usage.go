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
