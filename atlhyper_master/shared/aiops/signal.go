// 异常 → 人可读信号文本（时间线 / 风险接口 / AI 上下文共用一份写法）
package aiops

import (
	"fmt"
	"slices"
)

// 事件里哪些信号算「延迟异常」「错误率异常」（只在这里有一份）：方案的成功条件、抓剖析的建议、事件挂着哪几种错误、链路证据看什么共用
var (
	LatencySignals   = []string{MetricAPMHighP99Latency, MetricAPMP99Latency, "avg_latency", "service.p95", MetricSustainedLatency}
	ErrorRateSignals = []string{MetricAPMHighErrorRate, "apm_error_rate", "error_rate", MetricSustainedErrorRate}
)

// MetricConditionErrorRate 告警条件盯着一个服务的错误率时的指标键（model.ConditionMetrics 里的那一项）
const MetricConditionErrorRate = "service.error_rate"

// IsErrorRateSignal 这条信号说的是不是错误率异常：检测出来的，或告警条件盯着错误率过了线
func IsErrorRateSignal(metric string) bool {
	return metric == MetricConditionErrorRate || slices.Contains(ErrorRateSignals, metric)
}

// IsLatencySignal 这条信号说的是不是延迟异常
func IsLatencySignal(metric string) bool { return slices.Contains(LatencySignals, metric) }

// DescribeAnomaly 把一条异常渲染为一行文本；有附注时接在后面；从链路里另一个名字换过来的写明读自哪个服务
func DescribeAnomaly(a *AnomalyResult) string {
	text := describeAnomalyBody(a)
	if a.Note != "" {
		text += "；" + a.Note
	}
	if a.SourceKey != "" && a.SourceKey != a.EntityKey {
		text += "；读自链路服务 " + a.SourceKey
	}
	return text
}

// DescribeAnomalyForModel 同上，交给模型的写法：原文取 ModelDetail（没有时同 DescribeAnomaly）
func DescribeAnomalyForModel(a *AnomalyResult) string {
	if a.ModelDetail == "" {
		return DescribeAnomaly(a)
	}
	modelOnly := *a
	modelOnly.Detail = a.ModelDetail
	return DescribeAnomaly(&modelOnly)
}

func describeAnomalyBody(a *AnomalyResult) string {
	if a.Detail != "" {
		if cat := metricSpecs[a.MetricName].category; cat != "" {
			if a.MetricName == "critical_event" {
				return cat + " " + a.Detail // 「K8s 事件 Unhealthy: …」读起来比加冒号自然
			}
			return cat + ": " + a.Detail
		}
		return a.MetricName + ": " + a.Detail
	}
	if a.Deviation >= MaxDeviation {
		return fmt.Sprintf("%s 当前 %.2f，基线 %.2f（该指标此前从未波动）", MetricLabel(a.MetricName), a.CurrentValue, a.Baseline)
	}
	return fmt.Sprintf("%s 当前 %.2f，基线 %.2f（偏离 %.1fσ）", MetricLabel(a.MetricName), a.CurrentValue, a.Baseline, a.Deviation)
}
