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
	// NICDrops 这一段里网卡断开过的时刻（变更记录里的「节点的网卡断开过」，按时间先后）：网络曲线上的标记
	NICDrops []NICDropMark `json:"nicDrops"`
	HistorySpan
	// Mounts、Disks 每个分区的用量、每块盘的读写：只有主控存着的那种历史给（现查的只有根分区与主磁盘，在 Data 里）
	Mounts []MountHistory `json:"mounts,omitempty"`
	Disks  []DiskHistory  `json:"disks,omitempty"`
}

// NICDropMark 一次网卡断开（反复断开时几分钟合成一条）
type NICDropMark struct {
	At    string `json:"at"` // ISO 8601
	NIC   string `json:"nic"`
	Times int    `json:"times"`
}

// TimeSeriesPoint 时序数据点（对齐前端 Point 类型）
type TimeSeriesPoint struct {
	Timestamp string  `json:"timestamp"` // ISO 8601
	Value     float64 `json:"value"`
	// Min / Max 这一格里的最低、最高（Value 是平均）；只有主控存着的历史给，合起来的几条（network、diskIO）说不出、不给
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
	// Hours 按天的一格里只有几个小时有数；满一天的不带
	Hours int `json:"hours,omitempty"`
}
