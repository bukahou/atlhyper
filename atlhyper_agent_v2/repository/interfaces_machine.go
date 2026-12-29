package repository

import (
	"context"

	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// MachineMetricsRepository 不在 K8s 里的机器现在的指标
type MachineMetricsRepository interface {
	// ListMachineMetrics NodeName 是它登记的名字；一台都没有时是空的
	ListMachineMetrics(ctx context.Context) ([]metrics.NodeMetrics, error)
}

// MachineScriptRepository 不在 K8s 里的机器上的脚本
type MachineScriptRepository interface {
	// ListMachineScripts 现在有的脚本，各带最近十分钟里的几次；隔一阵多带一天多以来的（补上断开、Master 不在时跑的）。
	// 同一次会出现在好几回里，收的人按开始的时刻认
	ListMachineScripts(ctx context.Context) ([]machine.Script, error)
}
