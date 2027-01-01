// extractor_node.go 节点的深度指标（来自每台节点上的采集）。

package baseline

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// extractEnhancedNodeMetrics 从 OTel MetricsNodes 提取深度 Node 指标（磁盘 + PSI）
func extractEnhancedNodeMetrics(otel *cluster.OTelSnapshot) []aiops.MetricDataPoint {
	if otel == nil || len(otel.MetricsNodes) == 0 {
		return nil
	}

	var points []aiops.MetricDataPoint
	for i := range otel.MetricsNodes {
		node := &otel.MetricsNodes[i]
		key := aiops.EntityKey("_cluster", "node", node.NodeName)

		// 磁盘使用率（主磁盘）；别的盘由自带检测「盘快满了」看（alertcond）
		if disk := node.PrimaryVolume(); disk != nil {
			points = append(points, aiops.MetricDataPoint{
				EntityKey: key, MetricName: "disk_usage", Value: disk.UsagePct,
			})
		}

		// PSI 指标；还没有数、没采到时不给点
		if !node.HasRates(metrics.SectionPSI) {
			continue
		}
		points = append(points,
			aiops.MetricDataPoint{EntityKey: key, MetricName: "psi_cpu", Value: node.PSI.CPUSomePct},
			aiops.MetricDataPoint{EntityKey: key, MetricName: "psi_memory", Value: node.PSI.MemSomePct},
			aiops.MetricDataPoint{EntityKey: key, MetricName: "psi_io", Value: node.PSI.IOSomePct},
		)
	}
	return points
}
