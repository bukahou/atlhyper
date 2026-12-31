package mock

import (
	"context"
	"time"

	"AtlHyper/model_v3/metrics"
)

func (m *MetricsQueryRepository) ProgramUsage(ctx context.Context, nodeName string, from, to time.Time) (*metrics.ProgramUsage, error) {
	if m.ProgramUsageFn != nil {
		return m.ProgramUsageFn(ctx, nodeName, from, to)
	}
	return &metrics.ProgramUsage{Lists: []metrics.ProgramList{}}, nil
}
