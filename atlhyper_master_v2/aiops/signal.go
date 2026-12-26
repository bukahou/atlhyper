// atlhyper_master_v2/aiops/signal.go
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

// signalCategory 确定性异常的类别名；未登记的指标回退为指标名
var signalCategory = map[string]string{
	"critical_event":           "K8s 事件",
	"container_anomaly":        "容器异常",
	"deployment_impact":        "工作负载影响",
	"memory_pressure":          "节点压力",
	"disk_pressure":            "节点压力",
	"pid_pressure":             "节点压力",
	"apm_high_error_rate":      "APM 高错误率",
	"apm_high_p99_latency":     "APM 高延迟",
	"log_error_spike":          "日志错误尖峰",
	"job_failed":               "Job 失败",
	MetricRolloutStuck:         "发布卡住",
	MetricNoPods:               "工作负载影响",
	MetricMemoryFilling:        "内存快到上限",
	MetricSustainedErrorRate:   "错误率比平时高很多",
	MetricSustainedLatency:     "比平时慢很多",
	MetricSustainedRequestDrop: "请求比平时少很多",
	MetricSustainedErrorLogs:   "错误日志比平时多很多",
}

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
		if cat, ok := signalCategory[a.MetricName]; ok {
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
