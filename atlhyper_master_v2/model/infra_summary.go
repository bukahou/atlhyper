// atlhyper_master_v2/model/infra_summary.go
// 基础设施页顶上四个数与「按命名空间」（GET /api/v2/observe/metrics/summary）
package model

import "AtlHyper/model_v3/metrics"

// InfraSummary 节点读数的概要，与从 K8s 快照算的
type InfraSummary struct {
	NodeUsage
	// DiskPct 各节点主磁盘合计的已用比例；没有磁盘读数时为 null
	DiskPct    *float64         `json:"diskPct"`
	Capacity   InfraCapacity    `json:"capacity"`
	Requested  InfraRequested   `json:"requested"`
	Pods       InfraPods        `json:"pods"`
	Namespaces []NamespaceUsage `json:"namespaces"` // 按 CPU、内存占比中较大的一个从高到低
	// NodeMetricsOverdue 各台节点上装了 Agent、该送到了，却一台节点的读数都没有：多半是它们连不到 Station。没有装、旧版 Station 为 false
	NodeMetricsOverdue bool `json:"nodeMetricsOverdue"`
	// CPUPending 各台节点的 CPU 用量都还没有数：刚开始采，要两次采样才算得出（avgCpuPct、maxCpuPct 为 null）
	CPUPending bool `json:"cpuPending"`
}

// NodeUsage 有几台节点、平均与最高用到多少。没有读数的那几项为 null，⛔ 不给 0：没有数与真的是 0 要分得开
type NodeUsage struct {
	// TotalNodes / OnlineNodes 有几台、几台在线；不知道时为 null
	TotalNodes  *int `json:"totalNodes"`
	OnlineNodes *int `json:"onlineNodes"`
	// 各节点的平均与最高；一台都没有读数时为 null
	AvgCPUPct *float64 `json:"avgCpuPct"`
	AvgMemPct *float64 `json:"avgMemPct"`
	MaxCPUPct *float64 `json:"maxCpuPct"`
	MaxMemPct *float64 `json:"maxMemPct"`
	// MaxCPUTemp 最高的 CPU 温度；没有节点报温度时为 null
	MaxCPUTemp *float64 `json:"maxCpuTemp"`
}

// NodeUsageOf 有读数时的概要
func NodeUsageOf(s metrics.Summary) NodeUsage {
	u := NodeUsage{TotalNodes: &s.TotalNodes, OnlineNodes: &s.OnlineNodes, AvgCPUPct: &s.AvgCPUPct, AvgMemPct: &s.AvgMemPct, MaxCPUPct: &s.MaxCPUPct, MaxMemPct: &s.MaxMemPct}
	if s.MaxCPUTemp > 0 {
		u.MaxCPUTemp = &s.MaxCPUTemp
	}
	return u
}

// HasReadings 有没有节点的 CPU、内存读数
func (u NodeUsage) HasReadings() bool { return u.AvgCPUPct != nil && u.AvgMemPct != nil }

// InfraCapacity 集群总量
type InfraCapacity struct {
	CPUCores    float64 `json:"cpuCores"`    // 各节点 CPU 容量之和
	MemoryBytes int64   `json:"memoryBytes"` // 各节点内存容量之和
	DiskBytes   int64   `json:"diskBytes"`   // 各节点主磁盘容量之和
}

// InfraRequested Pod 申请的量占各节点可分配之和的比例
type InfraRequested struct {
	CPUPct    float64 `json:"cpuPct"`
	MemoryPct float64 `json:"memoryPct"`
}

// InfraPods Pod 槽位
type InfraPods struct {
	// Running 在跑的；Total 全部 Pod（与资源页签、Pod 列表同一个数，含已结束的）= Running + Finished + NotRunning
	Running    int `json:"running"`
	Total      int `json:"total"`
	Finished   int `json:"finished"`   // 已结束的（Succeeded / Failed，K8s 还没清掉）
	NotRunning int `json:"notRunning"` // 没结束也没在跑的（Pending 等）
	Capacity   int `json:"capacity"`   // 各节点可分配的 Pod 数之和
	PerNodeMax int `json:"perNodeMax"` // 单个节点最多能放几个
}

// NamespaceUsage 一个命名空间当前用掉的资源（metrics-server 的当前值）占集群可分配的比例
type NamespaceUsage struct {
	Name string `json:"name"`
	Pods int    `json:"pods"`
	// 没有 metrics-server 读数时为 null
	CPUPct    *float64 `json:"cpuPct"`
	MemoryPct *float64 `json:"memoryPct"`
}
