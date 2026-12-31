package model

// ServiceOperation 一个接口在所选时段里
type ServiceOperation struct {
	Name string `json:"name"`
	// Requests 几次（开着采样的服务按比例折算过），Failed 其中失败的
	Requests int64   `json:"requests"`
	Failed   int64   `json:"failed"`
	RPS      float64 `json:"rps"`
	ErrorPct float64 `json:"errorPct"`
	P50Ms    float64 `json:"p50Ms"`
	P95Ms    float64 `json:"p95Ms"`
	P99Ms    float64 `json:"p99Ms"`
	// FewRequests 收到的请求太少（不到 aiops.MinServiceRequests 个）：P95 差不多就是最慢的那一两个，不参与「最慢的接口」，排在后面
	FewRequests bool `json:"fewRequests"`
}
