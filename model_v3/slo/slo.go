// Package slo 定义 SLO 数据模型
//
// 数据源: Traefik (otel_metrics_sum + otel_metrics_histogram)
//
//	Linkerd (otel_metrics_gauge)
package slo

import "time"

// ============================================================
// IngressSLO — Traefik 入口服务级指标
// ============================================================

type IngressSLO struct {
	ServiceKey    string            `json:"serviceKey"`
	DisplayName   string            `json:"displayName"`
	RPS           float64           `json:"rps"`
	SuccessRate   float64           `json:"successRate"` // 百分数（0-100）
	ErrorRate     float64           `json:"errorRate"`   // 百分数（0-100）；与 APM 的比率（0-1）不同
	P50Ms         float64           `json:"p50Ms"`
	P90Ms         float64           `json:"p90Ms"`
	P95Ms         float64           `json:"p95Ms"`
	P99Ms         float64           `json:"p99Ms"`
	AvgMs         float64           `json:"avgMs"`
	StatusCodes   []StatusCodeCount `json:"statusCodes"`
	TotalRequests int64             `json:"totalRequests"`
	TotalErrors   int64             `json:"totalErrors"`

	// 延迟分布桶
	LatencyBuckets []LatencyBucket `json:"latencyBuckets,omitempty"`
	// LatencyCoarse 入口的耗时只分很少几档（见 Histogram.Coarse）：分位数落在一大格里，是估的；AvgMs 不受影响
	LatencyCoarse bool `json:"latencyCoarse,omitempty"`
	// HTTP 方法分布
	Methods []MethodCount `json:"methods,omitempty"`
}

// LatencyBucket 延迟分布桶
type LatencyBucket struct {
	LE    float64 `json:"le"`    // 上界 (ms)；Inf 时为最后一个有限边界
	Count int64   `json:"count"` // 请求数
	// Inf 超出最后一个边界的那一桶（没有上界）。旧版 Agent 不带，把它写成 LE 0
	Inf bool `json:"inf,omitempty"`
}

// MethodCount HTTP 方法计数
type MethodCount struct {
	Method string `json:"method"`
	Count  int64  `json:"count"`
}

// StatusClassRest 既不是 4xx 也不是 5xx 的合在一起的一类：更长的历史只存这两类各几个
const StatusClassRest = "2xx/3xx"

// StatusCodeCount HTTP 状态码分布
type StatusCodeCount struct {
	Code  string `json:"code"`
	Count int64  `json:"count"`
}

// ============================================================
// ServiceSLO — Linkerd 服务网格指标
// ============================================================

// ============================================================
// ServiceEdge — 服务间调用关系（Linkerd outbound）
// ============================================================

// ============================================================
// SLO 时序数据
// ============================================================

type DataPoint struct {
	Timestamp   time.Time `json:"timestamp"`
	RPS         float64   `json:"rps"`
	SuccessRate float64   `json:"successRate"`
	P50Ms       float64   `json:"p50Ms"`
	P99Ms       float64   `json:"p99Ms"`
}

type TimeSeries struct {
	Namespace string      `json:"namespace,omitempty"`
	Name      string      `json:"name"`
	Points    []DataPoint `json:"points"`
}

// ============================================================
// SLO 多窗口数据（1d/7d/30d 预聚合）
// ============================================================

// SLOWindowData 单个时间窗口的完整 SLO 数据
type SLOWindowData struct {
	Current  []IngressSLO      `json:"current"`            // 当前窗口聚合
	Previous []IngressSLO      `json:"previous,omitempty"` // 上一周期聚合（用于对比）
	History  []SLOHistoryPoint `json:"history,omitempty"`  // 时序数据
	// Coverage Current 之外各后端在这一档里的样本情况；旧版 Agent 不带（nil = 不知道没出现在 Current 的后端是没请求还是没采到）
	Coverage *SLOWindowCoverage `json:"coverage,omitempty"`

	// Mesh 数据（Linkerd 服务网格，按窗口时间范围聚合）
}

// SLOWindowCoverage 一档窗口里各后端有没有样本。Current 只列这段时间请求数有增加的后端；
// 不在 Current、也不在 IdleBackends 里的后端这段时间一个样本都没有（没采到）
type SLOWindowCoverage struct {
	// IdleBackends 这段时间有样本、但请求数没有增加的后端（看到了零流量；服务键，已排序）
	IdleBackends []string `json:"idleBackends"`
	// FirstAt / LastAt 这段时间里入口指标最早与最晚的样本（不分后端）：两者相隔比窗口短 = 数据还不满这个窗口。
	// 没有样本、查不到、旧版 Agent 时为 nil
	FirstAt *time.Time `json:"firstAt,omitempty"`
	LastAt  *time.Time `json:"lastAt,omitempty"`
	// Held 只有主控合出来的长窗口（LongWindows）有：其中有数的有多久，中间断过的不算
	Held time.Duration `json:"-"`
}

// SLOHistoryPoint 时序数据点（按桶聚合）
type SLOHistoryPoint struct {
	Timestamp     time.Time `json:"timestamp"`
	ServiceKey    string    `json:"serviceKey"`
	Availability  float64   `json:"availability"` // 0-100
	RPS           float64   `json:"rps"`
	ErrorRate     float64   `json:"errorRate"` // 0-100
	P95Ms         float64   `json:"p95Ms"`
	P99Ms         float64   `json:"p99Ms"`
	TotalRequests int64     `json:"totalRequests"`
	// TotalErrors 这一段的 5xx 个数（算进错误，同 IngressSLO.TotalErrors）；ClientErrors 4xx 个数（调用方的问题，不算错误）。
	// 都是确切的个数，扣过探测；ErrorRate 是它四舍五入后的百分数，按时间画个数时用这两个
	TotalErrors  int64 `json:"totalErrors,omitempty"`
	ClientErrors int64 `json:"clientErrors,omitempty"`
	// LatencyBuckets 这一段的延迟桶：Agent 组装时用（扣掉探测后重算 P95 / P99），不上报
	LatencyBuckets []LatencyBucket `json:"-"`
}

// ============================================================
// SLOSummary — 仪表盘摘要
// ============================================================

type SLOSummary struct {
	TotalServices    int     `json:"totalServices"`
	HealthyServices  int     `json:"healthyServices"`
	WarningServices  int     `json:"warningServices"`
	CriticalServices int     `json:"criticalServices"`
	AvgSuccessRate   float64 `json:"avgSuccessRate"`
	TotalRPS         float64 `json:"totalRps"`
	AvgP99Ms         float64 `json:"avgP99Ms"`
}
