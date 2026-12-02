// atlhyper_master_v2/gateway/handler/observe_metrics_helpers.go
// 节点预聚合时序的辅助函数
package observe

import (
	"time"

	"AtlHyper/model_v3/cluster"
)

// filterNodePointsByMinutes 按时间范围裁剪节点时序数据点
func filterNodePointsByMinutes(points []cluster.NodeMetricsPoint, minutes int) []cluster.NodeMetricsPoint {
	cutoff := time.Now().Add(-time.Duration(minutes) * time.Minute)
	result := make([]cluster.NodeMetricsPoint, 0, len(points))
	for _, p := range points {
		if !p.Timestamp.Before(cutoff) {
			result = append(result, p)
		}
	}
	return result
}
