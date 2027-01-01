package command

import (
	"errors"
	"fmt"
)

// MaxOperationRequests 一个接口的请求一次最多列几个
const MaxOperationRequests = 100

// TraceOperationParams operation_requests 用：只要这个接口收到请求的那一段满足条件的（耗时是那一段自己的，不是整条链路的）
type TraceOperationParams struct {
	// MaxDurationMs 只要比它短的（不含），与 min_duration_ms 一起圈出一段；0 = 不限
	MaxDurationMs float64 `json:"max_duration_ms,omitempty"`
	// FailedOnly 只要失败的，判法与接口统计的失败相同
	FailedOnly bool `json:"failed_only,omitempty"`
}

func (p TraceOperationParams) given() bool { return p.MaxDurationMs != 0 || p.FailedOnly }

func (p QueryTracesParams) validateOperation(action string) error {
	if action != TraceOperationLatency && action != TraceOperationRequests {
		if p.TraceOperationParams.given() {
			return fmt.Errorf("max_duration_ms / failed_only 只给 %s", TraceOperationRequests)
		}
		return nil
	}
	if p.Operation == "" {
		return fmt.Errorf("%s 须给出 operation", action)
	}
	if action == TraceOperationLatency {
		if p.TraceOperationParams.given() || p.MinDurationMs != 0 {
			return fmt.Errorf("%s 数的是全部请求，不按耗时与成败筛", TraceOperationLatency)
		}
		return nil
	}
	if p.MaxDurationMs < 0 || (p.MaxDurationMs > 0 && p.MaxDurationMs <= p.MinDurationMs) {
		return errors.New("max_duration_ms 须大于 min_duration_ms")
	}
	if p.Limit > MaxOperationRequests {
		return fmt.Errorf("%s 的 limit 最多 %d", TraceOperationRequests, MaxOperationRequests)
	}
	return nil
}
