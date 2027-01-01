package baseline

import (
	"testing"

	"AtlHyper/model_v3/apm"
)

// 只送一成链路的服务收到一个失败：估计一共 10 个，可真正看见的只有一个，不能当成 10 个来判
func TestTooFewFailures_CountsWhatArrived(t *testing.T) {
	row := apm.APMService{SpanCount: 40, ErrorCount: 1, SuccessRate: 0.975, Weight: 10}
	if !tooFewFailures(row) {
		t.Error("收到 40 个里失败 1 个，被当成失败够多")
	}
	row.SpanCount, row.ErrorCount, row.SuccessRate = 40, 12, 0.7
	if tooFewFailures(row) {
		t.Error("收到 40 个里失败 12 个，应当算失败够多")
	}
}
