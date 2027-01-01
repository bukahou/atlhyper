package model

import "time"

// trace_operations.go 链路页：每个接口一行（次数、一般、慢的、失败、一共占了多少时间），与点开一行看的分布和请求。

// TraceOperations GET /api/v2/observe/traces/operations
type TraceOperations struct {
	// Operations 一共占用时间多的在前；多到列不完时只有前面的（Total 是全部的个数）
	Operations []TraceOperation `json:"operations"`
	Total      int              `json:"total"`
	Failed     int              `json:"failed"` // 有失败的几个
	Slow       int              `json:"slow"`   // 比平时慢的几个
	// Services 这些接口是哪几个服务的，占用时间多的在前（按服务筛的选项；一个服务的几个环境算一个）
	Services []TraceOperationService `json:"services"`
	Window   DataWindow              `json:"window"`
}

// TraceOperationService 一个服务有几个接口
type TraceOperationService struct {
	Name       string `json:"name"`
	Namespace  string `json:"namespace"`
	Operations int    `json:"operations"`
}

// TraceOperation 一个服务的一个接口。只算它收到请求的那一段，与服务详情的接口表是同一批数
type TraceOperation struct {
	Service     string  `json:"service"`
	Namespace   string  `json:"namespace"`
	Environment string  `json:"environment"` // 没报环境为空串
	Name        string  `json:"name"`
	Requests    int64   `json:"requests"` // 开着采样的服务按比例折算过
	ErrorPct    float64 `json:"errorPct"`
	P50Ms       float64 `json:"p50Ms"`
	P95Ms       float64 `json:"p95Ms"`
	TotalMs     float64 `json:"totalMs"` // 这些请求的耗时加起来
	SharePct    float64 `json:"sharePct"`
	// BarPct 相对占得最多的那个接口，画条用
	BarPct float64 `json:"barPct"`
	// Slow P95 比这个服务平时最慢的时候（UsualMs）还慢
	Slow bool `json:"slow"`
	// UsualMs 这个服务平时最慢到多少（引擎的基线）；还没学好时为 null，那时不分快慢
	UsualMs *float64 `json:"usualMs"`
	// Sampling 应用只送来一部分链路时的说明；全送的、看不出来的为 null
	Sampling *TraceSampling `json:"sampling"`
}

// OperationLatency GET /api/v2/observe/traces/operations/latency：一个接口的请求各花了多久
type OperationLatency struct {
	Requests int64          `json:"requests"` // 折算过的，与柱子的个数同一种
	MinMs    float64        `json:"minMs"`
	MaxMs    float64        `json:"maxMs"`
	Bars     []OperationBar `json:"bars"` // 从快到慢；一个请求都没有时为空
	Sampling *TraceSampling `json:"sampling"`
}

// OperationBar 一根柱子：[FromMs, ToMs) 里有几个。每根宽的比例相同，不是一样多毫秒
type OperationBar struct {
	FromMs float64 `json:"fromMs"`
	ToMs   float64 `json:"toMs"`
	Count  int64   `json:"count"`
	// HeightPct 相对最高的那根，画图用
	HeightPct float64 `json:"heightPct"`
	Slow      bool    `json:"slow"` // P95 起的那几根
}

// OperationRequests GET /api/v2/observe/traces/operations/requests：一个接口的几个请求，都是慢的在前
type OperationRequests struct {
	Slowest []OperationRequest `json:"slowest"` // 最慢的几个；圈了一段耗时时是那一段里最慢的几个
	Failed  []OperationRequest `json:"failed"`  // 失败的几个；圈了一段耗时时不带
}

// OperationRequest 一个请求；耗时是这个接口自己那一段的，不是整条链路的
type OperationRequest struct {
	TraceID    string    `json:"traceId"`
	Timestamp  time.Time `json:"timestamp"`
	DurationMs float64   `json:"durationMs"`
	Failed     bool      `json:"failed"`
	Slow       bool      `json:"slow"`
	Status     string    `json:"status"` // HTTP 状态码；没有写的为空串
}
