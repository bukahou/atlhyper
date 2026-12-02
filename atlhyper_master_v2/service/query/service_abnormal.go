package query

import (
	"sort"
	"strings"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// abnormalMetrics 引擎按基线判出的这个服务的异常（分数高的在前），值换成显示单位：
// 比例（0–1）的错误率换成百分比；*_latency 为毫秒；rps / request_rate 为每秒请求；其余为个数
func abnormalMetrics(b *aiops.EntityBaseline) []model.ServiceAbnormalMetric {
	out := []model.ServiceAbnormalMetric{}
	if b == nil {
		return out
	}
	list := make([]*aiops.AnomalyResult, 0, len(b.Anomalies))
	for _, a := range b.Anomalies {
		if a != nil && a.IsAnomaly {
			list = append(list, a)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Score > list[j].Score })
	for _, a := range list {
		unit, scale := metricUnit(a.MetricName)
		out = append(out, model.ServiceAbnormalMetric{Metric: a.MetricName, Unit: unit, Current: round2(a.CurrentValue * scale), Baseline: round2(a.Baseline * scale)})
	}
	return out
}

func metricUnit(name string) (unit string, scale float64) {
	switch {
	case name == "apm_error_rate":
		return "pct", 100 // 引擎里是 0–1 的比例
	case strings.HasSuffix(name, "error_rate"):
		return "pct", 1 // 入口的错误率已是 0–100
	case strings.Contains(name, "latency"):
		return "ms", 1
	case name == "apm_rps" || name == "request_rate":
		return "rps", 1
	}
	return "count", 1
}
