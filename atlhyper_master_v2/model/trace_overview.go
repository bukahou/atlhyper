// atlhyper_master_v2/model/trace_overview.go
// 链路页顶上的四个数（GET /api/v2/observe/traces/overview）：某个服务在这个时间窗里的请求数、出错占比、P95、最慢的一段
package model

// TraceOverview 链路页的汇总；没指定服务时由后端选请求最多的那个，这个时间窗里没有服务时 service 为空串、各数为 0
type TraceOverview struct {
	Service   string  `json:"service"`
	Namespace string  `json:"namespace"`
	Requests  int64   `json:"requests"`
	ErrorPct  float64 `json:"errorPct"`
	P95Ms     float64 `json:"p95Ms"`
	// Slowest 时间占比最大的下游；没有下游时为 null
	Slowest *TraceSegment `json:"slowest"`
	// Services 这个时间窗里有链路的服务（筛选用），按请求数从多到少
	Services []string `json:"services"`
}

// TraceSegment 一个下游与它占的时间
type TraceSegment struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"` // service / database
	SharePct float64 `json:"sharePct"`
}
