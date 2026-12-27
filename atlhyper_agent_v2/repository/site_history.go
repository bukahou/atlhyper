package repository

import (
	"context"
	"time"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// SiteHistoryRepository 全站入口最近一段的每分钟曲线
type SiteHistoryRepository interface {
	// SiteHistory 到 now 为止最近 minutes 分钟，每分钟一个点：请求量、错误率、P95，算法与快照里入口「现在」的读数一样
	// （每个点看它之前 slo.IngressRecentWindow）。那一段没有请求的分钟没有点
	SiteHistory(ctx context.Context, now time.Time, minutes int) ([]cluster.SLOSitePoint, error)
}

// NodeHistoryRepository 一台节点最近一段的曲线（MetricsQueryRepository 满足）
type NodeHistoryRepository interface {
	GetNodeMetricsHistory(ctx context.Context, nodeName string, since time.Duration) (map[string][]metrics.Point, error)
}
