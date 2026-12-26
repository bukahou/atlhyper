package metrics

// 容量（S6）：Agent 从 ClickHouse 取的两份原料，Master 据此预测「多久用完」、比较「申请的和实际用的」。
// 日期一律是 UTC 的日历日（YYYY-MM-DD）。

import "time"

// CapacityDaily query_metrics/capacity_daily 的结果：每个对象每天的最大用量
type CapacityDaily struct {
	Nodes   []NodeMemoryDay `json:"nodes"`
	Volumes []VolumeDay     `json:"volumes"`
	// Disks 各节点每个已挂载的真实文件系统每天已用比例的最大值（挑哪一块由 Master 按主磁盘的规则定）；旧版 Agent 不带
	Disks []NodeDiskDay `json:"disks,omitempty"`
	// Truncated 行数到了上限、后面的没取（Master 记警告；正常集群远到不了）
	Truncated bool `json:"truncated,omitempty"`
}

// NodeMemoryDay 一个节点一天里内存用量的最大值（5 分钟平均后取最大，避免单个采样点的毛刺）
type NodeMemoryDay struct {
	Node       string  `json:"node"`
	Day        string  `json:"day"`
	MaxPct     float64 `json:"maxPct"`
	TotalBytes int64   `json:"totalBytes"`
}

// NodeDiskDay 一个节点上一个挂载点一天里已用比例的最大值（5 分钟平均后取最大，与节点内存同一做法）。
// 同一块设备挂在几个挂载点时各一行
type NodeDiskDay struct {
	Node       string  `json:"node"`
	Mount      string  `json:"mount"`
	Device     string  `json:"device"`
	FSType     string  `json:"fsType"`
	Day        string  `json:"day"`
	MaxPct     float64 `json:"maxPct"`
	TotalBytes int64   `json:"totalBytes"`
}

// VolumeDay 一个 PVC 一天里已用的最大值
type VolumeDay struct {
	Namespace     string `json:"namespace"`
	PVC           string `json:"pvc"`
	Day           string `json:"day"`
	MaxUsedBytes  int64  `json:"maxUsedBytes"`
	CapacityBytes int64  `json:"capacityBytes"`
}

// VolumeUsageNow 一个 PVC 现在的用量：最近几分钟各 Pod 最后一次上报里取最大（挂在几个 Pod 上时每个 Pod 各报一份），
// 每轮随快照上报，告警条件按它判存储卷用量
type VolumeUsageNow struct {
	Namespace     string `json:"namespace"`
	PVC           string `json:"pvc"`
	UsedBytes     int64  `json:"usedBytes"`
	CapacityBytes int64  `json:"capacityBytes"`
}

// VolumeSeries query_metrics/volume_series 的一项：一个 PVC 按格的用量（每格先按 Pod 平均再取最大；告警条件回放用）
type VolumeSeries struct {
	Namespace string        `json:"namespace"`
	PVC       string        `json:"pvc"`
	Points    []VolumePoint `json:"points"`
}

// VolumePoint 一格：At 是这一格的起点
type VolumePoint struct {
	At            time.Time `json:"at"`
	UsedBytes     int64     `json:"usedBytes"`
	CapacityBytes int64     `json:"capacityBytes"`
}

// ContainerUsage query_metrics/capacity_usage 的一行：一个 Pod 里一个容器在窗口内的实际用量
type ContainerUsage struct {
	Namespace string  `json:"namespace"`
	Pod       string  `json:"pod"`
	Container string  `json:"container"`
	CPUP95    float64 `json:"cpuP95"` // 核
	CPUMax    float64 `json:"cpuMax"`
	MemP95    int64   `json:"memP95"` // 字节
	MemMax    int64   `json:"memMax"`
	// FirstAt / LastAt 窗口内第一个、最后一个采样（RFC 3339，UTC）：数据够不够几天由它判断
	FirstAt string `json:"firstAt"`
	LastAt  string `json:"lastAt"`
	// Sampled CPU、内存各自有读数的整点小时；旧版 Agent 不带（nil：证明不了首末之间一直有读数）
	Sampled *UsageSampled `json:"sampled,omitempty"`
	// Throttling 最近一天被限流的情况；null = 没有设 CPU 上限、没有采到，或旧版 Station
	Throttling *ContainerThrottling `json:"throttling,omitempty"`
}

// UsageSampled 一个容器窗口内 CPU、内存各自有读数的整点小时，按连续的几段给（从早到晚）
type UsageSampled struct {
	CPU    []HourSpan `json:"cpu"`
	Memory []HourSpan `json:"memory"`
}

// HourSpan 连续几个都有读数的整点小时：From 是第一个小时的开头，To 是最后一个小时的结尾（不含）；RFC 3339，UTC
type HourSpan struct {
	From string `json:"from"`
	To   string `json:"to"`
}
