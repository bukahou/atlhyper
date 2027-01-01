package repository

import (
	"context"

	"AtlHyper/model_v3/cluster"
)

// TelemetryIntakeRepository 采集器自己报的：最近一天有没有收不下、写不进库的（每轮随快照上报）
type TelemetryIntakeRepository interface {
	// RecentTelemetryIntake 采集器没有抓自己时为 nil，不算错
	RecentTelemetryIntake(ctx context.Context) (*cluster.TelemetryIntake, error)
}
