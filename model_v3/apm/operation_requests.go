package apm

import "time"

// OperationRequest 一个接口收到的一个请求：耗时是它自己那一段的（一条链路里它前后还有别的服务）
type OperationRequest struct {
	TraceID    string    `json:"traceId"`
	Timestamp  time.Time `json:"timestamp"`
	DurationMs float64   `json:"durationMs"`
	Failed     bool      `json:"failed"`           // 判法与 OperationStats 的失败相同
	Status     string    `json:"status,omitempty"` // HTTP 状态码；没有写的为空串
}
