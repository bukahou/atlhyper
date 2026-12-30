package repository

import (
	"context"
	"time"

	"AtlHyper/model_v3/metrics"
)

// CapacityQueryRepository 容量（S6）的两份原料：每天的最大用量、各容器的实际用量
type CapacityQueryRepository interface {
	VolumeNowRepository
	// CapacityDaily 节点内存、节点各分区与 PVC 每天的最大用量（回看 since）
	CapacityDaily(ctx context.Context, since time.Duration) (*metrics.CapacityDaily, error)
	// CapacityUsage 各容器在窗口 since 内 CPU 与内存的 P95 和最大值，与最近一天被限流的情况
	CapacityUsage(ctx context.Context, since time.Duration) ([]metrics.ContainerUsage, error)
	// VolumeSeries 一个命名空间里各 PVC（pvc 不为空时只看它）最近 since、每格 step 的用量（告警条件回放）
	VolumeSeries(ctx context.Context, namespace, pvc string, since, step time.Duration) ([]metrics.VolumeSeries, error)
}

// VolumeNowRepository 各 PVC 现在的用量（每轮随快照上报，告警条件判存储卷用量）
type VolumeNowRepository interface {
	LatestVolumeUsage(ctx context.Context) ([]metrics.VolumeUsageNow, error)
}
