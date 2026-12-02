// atlhyper_master_v2/model/node_metrics.go
// 节点指标历史的 Web API 响应类型（camelCase JSON tag）
package model

import "time"

// NodeMetricsHistoryResponse 节点历史数据响应
// Data 按指标分组: { "cpu": [...], "memory": [...], "disk": [...], "temp": [...] }
type NodeMetricsHistoryResponse struct {
	NodeName string                       `json:"nodeName"`
	Start    time.Time                    `json:"start"`
	End      time.Time                    `json:"end"`
	Data     map[string][]TimeSeriesPoint `json:"data"`
}

// TimeSeriesPoint 时序数据点（对齐前端 Point 类型）
type TimeSeriesPoint struct {
	Timestamp string  `json:"timestamp"` // ISO 8601
	Value     float64 `json:"value"`
}
