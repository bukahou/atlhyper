// atlhyper_master_v2/model/node_metrics.go
// 节点指标历史的 Web API 响应类型（camelCase JSON tag）
package model

import (
	"time"

	"AtlHyper/model_v3/metrics"
)

// NodeMetricsHistoryResponse 节点历史数据响应
// Data 按指标分组: { "cpu": [...], "memory": [...], "disk": [...], "temp": [...] }
type NodeMetricsHistoryResponse struct {
	NodeName string                       `json:"nodeName"`
	Start    time.Time                    `json:"start"`
	End      time.Time                    `json:"end"`
	Data     map[string][]TimeSeriesPoint `json:"data"`
	// DiskIOUnavailable 主磁盘的读写取不到的原因（取得到为空）：lvm_volume = 系统盘是 LVM 等 device-mapper 卷，root_device = 系统盘只写着 /dev/root、认不出是哪块盘
	DiskIOUnavailable string `json:"diskIOUnavailable,omitempty"`
	// NICDrops 这一段里网卡断开过的时刻（变更记录里的「节点的网卡断开过」，按时间先后）：网络曲线上的标记
	NICDrops []NICDropMark `json:"nicDrops"`
}

// NICDropMark 一次网卡断开（反复断开时几分钟合成一条）
type NICDropMark struct {
	At    string `json:"at"` // ISO 8601
	NIC   string `json:"nic"`
	Times int    `json:"times"`
}

// DiskIOUnavailableOf 这块盘的读写取不到的原因；取得到为空
func DiskIOUnavailableOf(d *metrics.NodeDisk) string {
	switch {
	case d == nil:
		return ""
	case d.DeviceMapperVolume():
		return DiskIOUnavailableLVM
	case d.IOUnknown:
		return DiskIOUnavailableRoot
	}
	return ""
}

// DiskIOUnavailableRoot 系统盘只写着 /dev/root，认不出是哪块盘
const DiskIOUnavailableRoot = "root_device"

// DiskIOUnavailableLVM 系统盘是 LVM 等 device-mapper 卷，读写计数对不上这块盘
const DiskIOUnavailableLVM = "lvm_volume"

// TimeSeriesPoint 时序数据点（对齐前端 Point 类型）
type TimeSeriesPoint struct {
	Timestamp string  `json:"timestamp"` // ISO 8601
	Value     float64 `json:"value"`
}
