// series.go 按时间桶的曲线：服务的，与调用关系的。

package apm

import "time"

// ============================================================
// TimePoint — 服务时序数据点（ClickHouse 按需聚合）
// ============================================================

type TimePoint struct {
	Timestamp   time.Time `json:"timestamp"`
	RPS         float64   `json:"rps"`
	SuccessRate float64   `json:"successRate"` // 0-1
	AvgMs       float64   `json:"avgMs"`
	P50Ms       float64   `json:"p50Ms"`
	P95Ms       float64   `json:"p95Ms"`
	P99Ms       float64   `json:"p99Ms"`
	ErrorCount  int64     `json:"errorCount"` // 与 RPS 一样按采样的比例乘回去了
	Weight      float64   `json:"weight,omitempty"`
}

// ServiceTimeSeries 一个服务按时间桶的统计：每个点是那一桶里的请求（不是滚动窗口），桶长 StepSeconds；
// 每秒请求数按桶在时间窗里实际覆盖的秒数算（头尾两个桶只覆盖一部分）
type ServiceTimeSeries struct {
	Service   string `json:"service"`
	Namespace string `json:"namespace"`
	// Environment 哪个环境的曲线（空串 = 未标环境，或旧版 Agent 不分环境）
	Environment string      `json:"environment,omitempty"`
	StepSeconds int64       `json:"stepSeconds"`
	Points      []TimePoint `json:"points"`
}

// ServicesTimeSeries 各服务的按桶统计（服务列表的迷你曲线；每个点只有 RPS、SuccessRate、P95Ms）。
// Truncated = 行数到了上限，排在后面的服务没有曲线
type ServicesTimeSeries struct {
	StepSeconds int64               `json:"stepSeconds"`
	Truncated   bool                `json:"truncated"`
	Services    []ServiceTimeSeries `json:"services"`
}

// EdgeSeries 调用关系按格的统计（故障链依赖行的历史）：调用方 → 下游服务 / 数据库，每个点是那一格里的调用。
// Edges 里服务之间的由父段 JOIN 子段得出（被调方记的），服务调数据库的取调用一侧的段；
// Callers 是调用一侧的段（不含数据库调用）按（调用方、对端的原始属性）的按格统计，对端由主控解析。
// Truncated = 行数到了上限，排在后面的点没有取到
type EdgeSeries struct {
	StepSeconds int64            `json:"stepSeconds"`
	Truncated   bool             `json:"truncated"`
	Edges       []EdgeTimeSeries `json:"edges"`
	// Callers 旧版 Agent 没有（CallerSide = false）
	Callers []CallerEdgeSeries `json:"callers,omitempty"`
	// CallerSide 这一次取到了调用一侧的按格统计
	CallerSide bool `json:"callerSide,omitempty"`
	// CallerK8s 同 Topology.CallerK8s
	CallerK8s bool `json:"callerK8s,omitempty"`
}

// CallerEdgeSeries 调用方（Namespace/Service）调一个对端（CallerEdge 的那几项原始属性）按格的统计；Calls 是这段时间的调用总数
type CallerEdgeSeries struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	// Environment / K8sNamespace 同 CallerEdge（旧版 Agent 不带）
	Environment  string      `json:"environment,omitempty"`
	K8sNamespace string      `json:"k8sNamespace,omitempty"`
	PeerService  string      `json:"peerService"`
	PeerHost     string      `json:"peerHost"`
	PeerPort     string      `json:"peerPort"`
	Calls        int64       `json:"calls"`
	Points       []EdgePoint `json:"points"`
}

// EdgeTimeSeries 一条调用关系：Source 为「命名空间/服务」；Target 为「命名空间/服务」或数据库「种类:库名」，Kind 为 service / database；
// Calls 这段时间的调用总数（挑最忙的几条下游用）
type EdgeTimeSeries struct {
	Source string      `json:"source"`
	Target string      `json:"target"`
	Kind   string      `json:"kind"`
	Calls  int64       `json:"calls"`
	Points []EdgePoint `json:"points"`
}

// EdgePoint 一格里的调用次数与耗时的 P95（毫秒；Edges 里服务之间的是被调方的，其余是调用一侧的）
type EdgePoint struct {
	At    time.Time `json:"at"`
	Calls int64     `json:"calls"`
	P95Ms float64   `json:"p95Ms"`
	// Errors 失败的次数（只有调用一侧的按格统计有，规则与 CallerEdge.Errors 相同）
	Errors int64 `json:"errors,omitempty"`
}
