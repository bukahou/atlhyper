package metrics

// 容量（S6）：Agent 从 ClickHouse 取的两份原料，Master 据此预测「多久用完」、比较「申请的和实际用的」。
// 日期一律是 UTC 的日历日（YYYY-MM-DD）。

// CapacityDaily query_metrics/capacity_daily 的结果：每个对象每天的最大用量
type CapacityDaily struct {
	Nodes   []NodeMemoryDay `json:"nodes"`
	Volumes []VolumeDay     `json:"volumes"`
}

// NodeMemoryDay 一个节点一天里内存用量的最大值（5 分钟平均后取最大，避免单个采样点的毛刺）
type NodeMemoryDay struct {
	Node       string  `json:"node"`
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
}
