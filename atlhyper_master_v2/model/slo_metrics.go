package model

// SLOMetrics SLO 指标
type SLOMetrics struct {
	Availability float64 `json:"availability"`
	P95Latency   int     `json:"p95Latency"`
	P99Latency   int     `json:"p99Latency"`
	// P95Estimated 入口的耗时只分很少几档，两个分位都是估的；P95Floor 是分档本身就能证明的下限（毫秒，说不出为 0）
	P95Estimated   bool    `json:"p95Estimated"`
	P95Floor       int     `json:"-"`
	ErrorRate      float64 `json:"errorRate"`
	RequestsPerSec float64 `json:"requestsPerSec"`
	TotalRequests  int64   `json:"totalRequests"`
	// GoodRequests / BadRequests 把分子分母摆出来。低流量时百分比极具误导性：
	// 10 个请求错 1 个，可用率 90% 看着像事故，其实什么都没发生。
	GoodRequests int64 `json:"goodRequests"`
	BadRequests  int64 `json:"badRequests"`
}

// JudgedP95 判「超没超目标」用的 P95：估出来的不拿来下结论，只认分档能证明的下限
func (m *SLOMetrics) JudgedP95() int {
	if m.P95Estimated {
		return m.P95Floor
	}
	return m.P95Latency
}
