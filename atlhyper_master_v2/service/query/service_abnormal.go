package query

import (
	"math"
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

// metricRanges 这个服务每项有基线的指标平时的范围：基线 ± AnomalyThreshold·σ（引擎判异常用的同一个阈值），
// 换成显示单位、下限不低于 0；前 ColdStartMinCount 个点只学习，标 learning
func metricRanges(b *aiops.EntityBaseline) []model.ServiceMetricRange {
	out := []model.ServiceMetricRange{}
	if b == nil {
		return out
	}
	for _, s := range b.States {
		if s == nil {
			continue
		}
		unit, scale := metricUnit(s.MetricName)
		spread := aiops.AnomalyThreshold * math.Sqrt(math.Max(s.Variance, 0))
		out = append(out, model.ServiceMetricRange{
			Metric: s.MetricName, Unit: unit,
			Baseline: round2(s.EMA * scale), Low: round2(math.Max(s.EMA-spread, 0) * scale), High: round2((s.EMA + spread) * scale),
			Learning: s.Count <= aiops.ColdStartMinCount, Samples: s.Count, LearnAfter: aiops.ColdStartMinCount,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Metric < out[j].Metric })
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
	case strings.HasSuffix(name, "_bytes"):
		return "bytes", 1
	}
	return "count", 1
}
