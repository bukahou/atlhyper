package cluster

// time_series.go 快照里各种按时间排的曲线

import (
	"time"
)

// NodeMetricsTimeSeries 单节点预聚合时序
type NodeMetricsTimeSeries struct {
	NodeName string             `json:"nodeName"`
	Points   []NodeMetricsPoint `json:"points"`
}

// NodeMetricsPoint 节点指标时序数据点（1 分钟粒度，25 字段）
type NodeMetricsPoint struct {
	Timestamp time.Time `json:"timestamp"`

	// CPU（7 字段）
	CPUPct    float64 `json:"cpuPct"`
	UserPct   float64 `json:"userPct"`
	SystemPct float64 `json:"systemPct"`
	IOWaitPct float64 `json:"iowaitPct"`
	Load1     float64 `json:"load1"`
	Load5     float64 `json:"load5"`
	Load15    float64 `json:"load15"`

	// Memory（2 字段）
	MemPct       float64 `json:"memPct"`
	SwapUsagePct float64 `json:"swapUsagePct"`

	// Disk — 主磁盘（4 字段）
	DiskPct       float64 `json:"diskPct"`
	DiskReadBps   float64 `json:"diskReadBps"`
	DiskWriteBps  float64 `json:"diskWriteBps"`
	DiskIOUtilPct float64 `json:"diskIOUtilPct"`

	// Network — 主网卡（4 字段）
	NetRxBps    float64 `json:"netRxBps"`
	NetTxBps    float64 `json:"netTxBps"`
	NetRxPktSec float64 `json:"netRxPktSec"`
	NetTxPktSec float64 `json:"netTxPktSec"`

	// Temperature（1 字段）
	CPUTempC float64 `json:"cpuTempC"`

	// PSI（3 字段）
	CPUSomePct float64 `json:"cpuSomePct"`
	MemSomePct float64 `json:"memSomePct"`
	IOSomePct  float64 `json:"ioSomePct"`

	// TCP（2 字段）
	TCPEstab    int64 `json:"tcpEstab"`
	SocketsUsed int64 `json:"socketsUsed"`
}

// SLOServiceTimeSeries 单服务预聚合时序
type SLOServiceTimeSeries struct {
	ServiceName string         `json:"serviceName"`
	Points      []SLOTimePoint `json:"points"`
}

// SLOTimePoint SLO 时序数据点（1 分钟粒度，7 字段）
// SLOSitePoint 全站一分钟的点；P95Ms 为 nil = 各入口的桶边界不一样，相加不了
type SLOSitePoint struct {
	Timestamp time.Time `json:"timestamp"`
	RPS       float64   `json:"rps"`
	ErrorRate float64   `json:"errorRate"` // 百分数
	P95Ms     *float64  `json:"p95Ms"`
}

type SLOTimePoint struct {
	Timestamp   time.Time `json:"timestamp"`
	RPS         float64   `json:"rps"`
	SuccessRate float64   `json:"successRate"`
	P50Ms       float64   `json:"p50Ms"`
	// P95Ms 旧版 Agent 不上报，为 0
	P95Ms     float64 `json:"p95Ms,omitempty"`
	P99Ms     float64 `json:"p99Ms"`
	ErrorRate float64 `json:"errorRate"`
}

// APMServiceTimeSeries 单服务 APM 预聚合时序
type APMServiceTimeSeries struct {
	ServiceName string `json:"serviceName"`
	Namespace   string `json:"namespace"`
	// Environment 哪个环境的曲线（空串 = 未标环境；旧版 Agent 不分环境）
	Environment string `json:"environment,omitempty"`
	// StepSeconds 每点覆盖多长；0 = Agent 汇聚的每分钟一点（最近 1 小时的滚动采样）
	StepSeconds int64          `json:"stepSeconds,omitempty"`
	Points      []APMTimePoint `json:"points"`
}

// APMEdgeTimeSeries 一条调用关系最近 1h 的每分钟点（与服务拓扑同一个 15 分钟滚动窗口，每分钟采一次）
type APMEdgeTimeSeries struct {
	Source string         `json:"source"` // 调用方：命名空间/服务名
	Target string         `json:"target"` // 下游：服务为 命名空间/服务名，数据库为 系统:库名
	Points []APMEdgePoint `json:"points"`
}

// APMEdgePoint 调用关系时序的一点
type APMEdgePoint struct {
	Timestamp time.Time `json:"timestamp"`
	RPS       float64   `json:"rps"`
	AvgMs     float64   `json:"avgMs"`
	P95Ms     float64   `json:"p95Ms"`
	ErrorRate float64   `json:"errorRate"` // 0–1
}

// APMTimePoint APM 时序数据点（1 分钟粒度）
type APMTimePoint struct {
	Timestamp   time.Time `json:"timestamp"`
	RPS         float64   `json:"rps"`
	SuccessRate float64   `json:"successRate"`
	AvgMs       float64   `json:"avgMs"`
	P50Ms       float64   `json:"p50Ms"`
	P95Ms       float64   `json:"p95Ms"`
	P99Ms       float64   `json:"p99Ms"`
	ErrorCount  int64     `json:"errorCount"`       // 与 RPS 一样按采样的比例乘回去了
	Weight      float64   `json:"weight,omitempty"` // 平均收到一个抵几个（apm.APMService.Weight）
}
