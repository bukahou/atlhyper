package repository

import (
	"context"

	"AtlHyper/model_v3/metrics"
)

// MachineMetricsRepository 不在 K8s 里的机器现在的指标
type MachineMetricsRepository interface {
	// ListMachineMetrics NodeName 是它登记的名字；一台都没有时是空的
	ListMachineMetrics(ctx context.Context) ([]metrics.NodeMetrics, error)
}
