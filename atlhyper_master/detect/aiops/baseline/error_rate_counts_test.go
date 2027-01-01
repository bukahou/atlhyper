package baseline

import (
	"math"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 高错误率的证据值与基线的错误率按次数取（次数与成功率对得上时），不取四舍五入过的成功率：15001/100000 是 0.15001，不是 0.15；
// 没有次数（旧 Agent）时照旧按成功率（阳性对照）
func TestAPMErrorRate_EvidenceFromCounts(t *testing.T) {
	key := aiops.EntityKey("shop", "service", "checkout")
	for _, c := range []struct {
		name          string
		errors, spans int64
		successRate   float64
		want          float64
	}{
		{"有次数", 15001, 100000, 0.85, 0.15001},
		{"没有次数", 0, 0, 0.8, 0.2},
	} {
		t.Run(c.name, func(t *testing.T) {
			otel := &cluster.OTelSnapshot{APMServices: []apm.APMService{
				{Name: "checkout", Namespace: "shop", SpanCount: c.spans, ErrorCount: c.errors, SuccessRate: c.successRate, P99Ms: 120, RPS: 1},
			}}
			r := findResult(ExtractOTelDeterministicAnomalies(otel), key, "apm_high_error_rate")
			if r == nil || math.Abs(r.CurrentValue-c.want) > 1e-12 {
				t.Fatalf("证据值：%+v，want %v", r, c.want)
			}
			if c.spans == 0 {
				return
			}
			found := false
			for _, p := range extractAPMMetrics(otel) {
				if p.EntityKey == key && p.MetricName == "apm_error_rate" {
					found = true
					if math.Abs(p.Value-c.want) > 1e-12 {
						t.Errorf("基线的错误率：%v，want %v", p.Value, c.want)
					}
				}
			}
			if !found {
				t.Error("请求够数时出错误率")
			}
		})
	}
}
