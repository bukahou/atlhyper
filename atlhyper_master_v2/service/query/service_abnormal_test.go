package query

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 只列判为异常的、分数高的在前，值换成显示单位（链路错误率从比例换成百分比）
func TestAbnormalMetrics(t *testing.T) {
	b := &aiops.EntityBaseline{Anomalies: []*aiops.AnomalyResult{
		{MetricName: "apm_rps", CurrentValue: 12, Baseline: 11, IsAnomaly: false},
		{MetricName: "apm_p99_latency", CurrentValue: 900, Baseline: 120, Score: 0.6, IsAnomaly: true},
		{MetricName: "apm_error_rate", CurrentValue: 0.05, Baseline: 0.001, Score: 0.9, IsAnomaly: true},
	}}
	got := abnormalMetrics(b)
	if len(got) != 2 || got[0].Metric != "apm_error_rate" || got[0].Unit != "pct" || got[0].Current != 5 || got[1].Unit != "ms" {
		t.Errorf("%+v", got)
	}
	if out := abnormalMetrics(nil); out == nil || len(out) != 0 {
		t.Error("没有基线时为空数组")
	}
}
