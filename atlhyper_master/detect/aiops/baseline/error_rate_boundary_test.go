package baseline

import (
	"math"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 确定性高错误率「超过 15%」：有次数时按次数做整数比较，正好等于 15% 的不算；
// 成功率按 Agent 的写法四舍五入到四位，判定不受它与浮点误差影响
func TestHighErrorRate_BoundaryByCounts(t *testing.T) {
	agentRate := func(errors, spans int64) float64 {
		return math.Round((1-float64(errors)/float64(spans))*10000) / 10000
	}
	key := aiops.EntityKey("shop", "service", "checkout")
	cases := []struct {
		name          string
		errors, spans int64
		successRate   float64 // 0 = 按次数照 Agent 的写法算
		want          bool
	}{
		{"3/20 正好 15%：不算超过", 3, 20, 0, false},
		{"4/20 是 20%：超过", 4, 20, 0, true},
		{"2/20 是 10%：不到", 2, 20, 0, false},
		{"15000/100000 正好 15%：不算超过", 15000, 100000, 0, false},
		{"14999/100000：不到（四舍五入后与 15% 相同）", 14999, 100000, 0, false},
		{"15001/100000：超过（四舍五入后与 15% 相同）", 15001, 100000, 0, true},
		{"10/10 全错：超过", 10, 10, 0, true},
		{"0/100 全对：不到", 0, 100, 0, false},
		// 没有次数（只有成功率）：按成功率的万分位比较
		{"没有次数、成功率 0.85：不算超过", 0, 0, 0.85, false},
		{"没有次数、成功率 0.8499：超过", 0, 0, 0.8499, true},
		{"没有次数、成功率 0.86：不到", 0, 0, 0.86, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rate := c.successRate
			if c.spans > 0 {
				rate = agentRate(c.errors, c.spans)
			}
			otel := &cluster.OTelSnapshot{APMServices: []apm.APMService{
				{Name: "checkout", Namespace: "shop", SpanCount: c.spans, ErrorCount: c.errors, SuccessRate: rate, P99Ms: 120, RPS: 1},
			}}
			got := findResult(ExtractOTelDeterministicAnomalies(otel), key, "apm_high_error_rate") != nil
			if got != c.want {
				t.Errorf("%d/%d（成功率 %v）：判为 %v，应为 %v", c.errors, c.spans, rate, got, c.want)
			}
		})
	}
}
