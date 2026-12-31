package model

import "time"

// 历史从哪里来（HistorySpan.Source）
const (
	HistoryLive   = "live"   // 现查 ClickHouse，或最近一小时的快照
	HistoryStored = "stored" // 主控自己存着的，按小时或按天，每格有最低、平均、最高
)

// HistorySpan 这份历史从哪里来、多长一格、从哪一刻开始有数
type HistorySpan struct {
	Source string `json:"source"`
	// StepSeconds 一格多长：3600 或 86400（一天从 UTC 0 点起）；现查的不带
	StepSeconds int64 `json:"stepSeconds,omitempty"`
	// DataFrom 这一类从哪一刻开始存着（再往前是装上之前，不是没有用量）；一格都没存时不带，现查的也不带
	DataFrom *time.Time `json:"dataFrom,omitempty"`
}

// MountHistory 一个已挂载的分区用了多少（百分比）。同一个设备挂在几处时只有路径最短的那一处
type MountHistory struct {
	Mount      string            `json:"mount"`
	Device     string            `json:"device"`
	TotalBytes int64             `json:"totalBytes"` // 最近一格里一共多大
	Used       []TimeSeriesPoint `json:"used"`
}

// DiskHistory 一块整盘的读写（字节每秒）
type DiskHistory struct {
	Device  string            `json:"device"`
	Primary bool              `json:"primary"` // 最近一格里是不是主磁盘（diskRead、diskWrite 那两条画的那一块）
	Read    []TimeSeriesPoint `json:"read"`
	Write   []TimeSeriesPoint `json:"write"`
}

// ServiceHistory 一个服务主控存着的历史
type ServiceHistory struct {
	Service string `json:"service"`
	// Namespace 请求里给的；没给时按存着的补，同名的不止一个命名空间时为空串
	Namespace string    `json:"namespace"`
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	HistorySpan
	// Points 集群有数、它没有请求的那一格是 0 个；它第一次出现之前、集群也没有数的不出点
	Points []ServiceHistoryPoint `json:"points"`
	// Total 整段合起来的：耗时分布相加再取分位，不是各格的平均
	Total ServiceRequestStats `json:"total"`
}

// ServiceRequestStats 一批请求的统计；一个请求都没有时没有成功率与延迟
type ServiceRequestStats struct {
	Requests    int64    `json:"requests"` // 有采样时是估计的个数，ErrorCount 同
	ErrorCount  int64    `json:"errorCount"`
	SuccessRate *float64 `json:"successRate,omitempty"` // 0–1
	AvgMs       *float64 `json:"avgMs,omitempty"`
	P50Ms       *float64 `json:"p50Ms,omitempty"`
	P95Ms       *float64 `json:"p95Ms,omitempty"`
	P99Ms       *float64 `json:"p99Ms,omitempty"`
}

// ServiceHistoryPoint 一格（一小时或一天）
type ServiceHistoryPoint struct {
	Timestamp time.Time `json:"timestamp"`
	RPS       float64   `json:"rps"` // 按这一格里有数的那几小时平均
	ServiceRequestStats
	// Hours 按天的一格里集群只有几个小时有数；满一天的不带
	Hours int `json:"hours,omitempty"`
	// PerHour、SlowestHour 按天的才有，几个环境或命名空间合在一起时说不出、不给
	PerHour     *RequestsPerHour `json:"requestsPerHour,omitempty"`
	SlowestHour *SlowestHour     `json:"slowestHour,omitempty"`
}

// RequestsPerHour 那天各小时的请求数，最少、最多各多少
type RequestsPerHour struct {
	Fewest int64 `json:"fewest"`
	Most   int64 `json:"most"`
}

// SlowestHour 那天 P95 最高的一小时：坏了一小时的那天，整天的 P95 看不出来。只有一两个请求的不能当真
type SlowestHour struct {
	At       time.Time `json:"at"`
	P95Ms    float64   `json:"p95Ms"`
	Requests int64     `json:"requests"`
}
