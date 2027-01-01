package services

import (
	"math"
	"sort"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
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
		out = append(out, model.ServiceAbnormalMetric{Metric: a.MetricName, Unit: unit, Current: shown(unit, a.CurrentValue*scale), Baseline: shown(unit, a.Baseline*scale)})
	}
	return out
}

// metricRanges 这个服务每项有基线的指标平时的范围（aiops.UsualRangeOf：与异常检测同一个 k、σ 有下限，方案的成功条件也用它），
// 换成显示单位；前 ColdStartMinCount 个点只学习，标 learning
func metricRanges(b *aiops.EntityBaseline) []model.ServiceMetricRange {
	out := []model.ServiceMetricRange{}
	if b == nil {
		return out
	}
	for _, s := range b.States {
		if s == nil {
			continue
		}
		out = append(out, metricRange(s))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Metric < out[j].Metric })
	return out
}

// metricRange 一项指标平时的范围，换成显示单位
func metricRange(s *aiops.BaselineState) model.ServiceMetricRange {
	unit, scale := metricUnit(s.MetricName)
	r := aiops.UsualRangeOf(s)
	return model.ServiceMetricRange{
		Metric: s.MetricName, Unit: unit,
		Baseline: shown(unit, r.EMA*scale), Low: shown(unit, r.Low*scale), High: shown(unit, r.High*scale),
		Learning: r.Learning, Samples: r.Samples, LearnAfter: aiops.ColdStartMinCount,
	}
}

// metricBand 一项指标平时的范围（画在曲线上的带）；基线里没有这项时为 nil
func metricBand(b *aiops.EntityBaseline, metric string) *model.ServiceMetricRange {
	if b == nil {
		return nil
	}
	for _, s := range b.States {
		if s != nil && s.MetricName == metric {
			r := metricRange(s)
			return &r
		}
	}
	return nil
}

// shown 显示单位下的值留几位：请求量常常远小于 1 次/秒（几分钟一个请求），按两位小数会变成 0，不到 1 时留三位有效数字；其余两位小数
func shown(unit string, v float64) float64 {
	if unit != "rps" || v == 0 || math.Abs(v) >= 1 {
		return Round2(v)
	}
	scale := math.Pow(10, 2-math.Floor(math.Log10(math.Abs(v))))
	return math.Round(v*scale) / scale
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
