package command

import (
	"context"

	"AtlHyper/model_v3/command"
)

// handleCheckConformance 接入体检现查一个服务名，交回这次的结果
func (s *commandService) handleCheckConformance(ctx context.Context, cmd *command.Command) (any, error) {
	if s.conformance == nil {
		return nil, errClickHouseNotConfigured
	}
	var p command.CheckConformanceParams
	if err := parseQuery(cmd, &p); err != nil {
		return nil, err
	}
	return s.conformance.RecheckService(ctx, p.Service)
}
