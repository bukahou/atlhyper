// atlhyper_master_v2/aiops/baseline/extractor_enhanced.go
// Enhanced 层：从 OTelSnapshot 提取 APM / 日志 / 深度 Node 指标 + 确定性异常
// Basic 层函数在 extractor.go 中，本文件不依赖也不修改 Basic 层逻辑
package baseline

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
)

// ==================== 确定性异常阈值 ====================

const (
	apmErrorRatePercent    = aiops.HighErrorRatePercent  // 确定性高错误率的门槛；判定见 apmErrorRateOver
	apmErrorRateThreshold  = apmErrorRatePercent / 100.0 // 同一个门槛的小数写法（异常结果里的基线与偏离）
	apmP99LatencyThreshold = apm.HighP99LatencyMs        // APM P99 超过它算高延迟；Agent 认慢请求用同一条线
	LogErrorSpikeCount     = 500                         // 集群最近 5 分钟（logmodel.SummaryWindow）的错误日志超过这么多条算激增
)

// ==================== 指标提取 ====================

// extractAPMMetrics 从 APMServices 提取 APM 指标：请求量每轮都出；
// P99 与错误率只在窗口里的请求够 aiops.MinServiceRequests 个时出（不够时这一轮没有这两项，不学进基线、也不拿它们判异常，
// 5% 的硬线随之不判；超过 15% 的确定性判定在 ExtractOTelDeterministicAnomalies，不看请求数）；错误率还要有 aiops.MinFailures 个失败才判
func extractAPMMetrics(otel *cluster.OTelSnapshot) []aiops.MetricDataPoint {
	if otel == nil || len(otel.APMServices) == 0 {
		return nil
	}

	points := make([]aiops.MetricDataPoint, 0, len(otel.APMServices)*3)
	for _, svc := range otel.APMServices {
		key := aiops.ServiceKey(svc.Namespace, svc.Name, svc.Environment)
		// 与上一次是同一批请求的（Repeated）照出点，但只沿用上一次的判定、不学进基线
		points = append(points, aiops.MetricDataPoint{EntityKey: key, MetricName: "apm_rps", Value: svc.RPS, Repeat: svc.Repeated})
		if svc.SpanCount >= aiops.MinServiceRequests {
			points = append(points,
				aiops.MetricDataPoint{EntityKey: key, MetricName: "apm_error_rate", Value: apmErrorRate(svc), Repeat: svc.Repeated, TooFew: tooFewFailures(svc)},
				aiops.MetricDataPoint{EntityKey: key, MetricName: aiops.MetricAPMP99Latency, Value: svc.P99Ms, Repeat: svc.Repeated},
			)
		}
	}
	return points
}

// extractRuntimeMetrics 从各服务运行时最新值提取：协程（线程）数、堆、占满的连接池个数，落在服务实体上；没上报的项不出点。
// 前两项和自己平时比，刚起来的（started）不出：这时候和平时不一样是常事；占满的连接池按绝对阈值（AbsoluteThresholds）直接判
func extractRuntimeMetrics(otel *cluster.OTelSnapshot, started func(namespace, service string) bool) []aiops.MetricDataPoint {
	if otel == nil {
		return nil
	}
	var points []aiops.MetricDataPoint
	keys := aiops.ServiceKeyIndexOf(otel) // 运行时最新值还不分环境：按这一轮服务清单认
	for _, r := range otel.RuntimeNow {
		key, settled := keys.Key(r.Namespace, r.Service), !started(r.Namespace, r.Service)
		if r.Goroutines != nil && settled {
			points = append(points, aiops.MetricDataPoint{EntityKey: key, MetricName: aiops.MetricRuntimeGoroutines, Value: *r.Goroutines})
		}
		if r.HeapBytes != nil && settled {
			points = append(points, aiops.MetricDataPoint{EntityKey: key, MetricName: aiops.MetricRuntimeHeapBytes, Value: *r.HeapBytes})
		}
		if len(r.Pools) > 0 {
			saturated := 0
			for _, p := range r.Pools {
				if p.Saturated() {
					saturated++
				}
			}
			points = append(points, aiops.MetricDataPoint{EntityKey: key, MetricName: aiops.MetricDBPoolSaturated, Value: float64(saturated)})
		}
	}
	return points
}

// extractLogMetrics 从 LogsSummary 提取日志指标：集群级的 ERROR / WARN 计数落在 logs/global 上，
// 按服务的 ERROR 计数落在各服务实体上（旧版 Agent 的概要里没有按服务的计数，此时只有集群级）
func extractLogMetrics(otel *cluster.OTelSnapshot) []aiops.MetricDataPoint {
	if otel == nil || otel.LogsSummary == nil {
		return nil
	}

	var points []aiops.MetricDataPoint

	// 全局日志计数（来自 Summary）
	if len(otel.LogsSummary.SeverityCounts) > 0 {
		globalKey := aiops.EntityKey("_cluster", "logs", "global")
		if errCount, ok := otel.LogsSummary.SeverityCounts["ERROR"]; ok && errCount > 0 {
			points = append(points, aiops.MetricDataPoint{
				EntityKey: globalKey, MetricName: LogErrorMetric, Value: float64(errCount), TooFew: errCount < aiops.MinFailures,
			})
		}
		if warnCount, ok := otel.LogsSummary.SeverityCounts["WARN"]; ok && warnCount > 0 {
			points = append(points, aiops.MetricDataPoint{
				EntityKey: globalKey, MetricName: "log_warn_count", Value: float64(warnCount), TooFew: warnCount < aiops.MinFailures,
			})
		}
	}

	// 服务级 ERROR 计数：实体键与 APM 服务指标同一拼法（命名空间 + 服务名），对不上 K8s Service 的也照常发出
	listed := make(map[string]bool, len(otel.LogsSummary.ServiceErrors))
	keys := aiops.ServiceKeyIndexOf(otel) // 日志没报环境时按这一轮服务清单认
	for _, se := range otel.LogsSummary.ServiceErrors {
		key := keys.ResolveReported(se.Namespace, se.Service, se.Environment).Key()
		listed[key] = true
		if se.Count <= 0 {
			continue
		}
		points = append(points, aiops.MetricDataPoint{EntityKey: key, MetricName: LogErrorMetric, Value: float64(se.Count), TooFew: se.Count < aiops.MinFailures})
	}

	// 有链路数据、这一轮不在错误清单里的服务补一个 0：清单只列出错的服务，不补时没出过错的服务学不到「平时是 0」，
	// 冷启动的「连续 10 个 0 之后第一个非零值立即检测」用不上
	if completeServiceErrors(otel) {
		for _, svc := range otel.APMServices {
			key := aiops.ServiceKey(svc.Namespace, svc.Name, svc.Environment)
			if listed[key] {
				continue
			}
			listed[key] = true
			points = append(points, aiops.MetricDataPoint{EntityKey: key, MetricName: LogErrorMetric, Value: 0, TooFew: true})
		}
	}

	return points
}

// completeServiceErrors 这一轮按服务的错误清单能当「不在清单里 = 没出错」用：日志这一路这一轮真查到（Agent 没标沿用 / 没采到）、
// Agent 带了清单（旧版不带）、清单没到条数上限（到了可能截掉了别的出错服务）
func completeServiceErrors(otel *cluster.OTelSnapshot) bool {
	if otel.LogsSummary.ServiceErrors == nil || len(otel.LogsSummary.ServiceErrors) >= logmodel.MaxServiceErrors {
		return false
	}
	return !slices.ContainsFunc(otel.StaleSignals, func(k cluster.StaleKind) bool { return k.Kind == cluster.OTelSignalLogs })
}

// LogErrorMetric 错误日志条数这项指标：集群级落在 logs/global 上，按服务的落在各服务实体上
const LogErrorMetric = "log_error_count"

// ElevatedLogServices 这一轮按服务的错误日志条数判成异常（高于基线，或触了硬线）的服务实体键，按键排、不重复。
// 判断就是基线检测的结果（AnomalyResult.IsAnomaly），这里不另设门槛；冷启动还在学的没有结果，不在其中
func ElevatedLogServices(results []*aiops.AnomalyResult) []string {
	seen := map[string]bool{}
	var keys []string
	for _, r := range results {
		if r == nil || !r.IsAnomaly || r.MetricName != LogErrorMetric || seen[r.EntityKey] {
			continue
		}
		if _, typ, _ := aiops.SplitEntityKey(r.EntityKey); typ != "service" {
			continue
		}
		seen[r.EntityKey] = true
		keys = append(keys, r.EntityKey)
	}
	sort.Strings(keys)
	return keys
}

// extractEnhancedNodeMetrics 从 OTel MetricsNodes 提取深度 Node 指标（磁盘 + PSI）
func extractEnhancedNodeMetrics(otel *cluster.OTelSnapshot) []aiops.MetricDataPoint {
	if otel == nil || len(otel.MetricsNodes) == 0 {
		return nil
	}

	var points []aiops.MetricDataPoint
	for i := range otel.MetricsNodes {
		node := &otel.MetricsNodes[i]
		key := aiops.EntityKey("_cluster", "node", node.NodeName)

		// 磁盘使用率（主磁盘）
		if disk := node.GetPrimaryDisk(); disk != nil {
			points = append(points, aiops.MetricDataPoint{
				EntityKey: key, MetricName: "disk_usage", Value: disk.UsagePct,
			})
		}

		// PSI 指标
		points = append(points,
			aiops.MetricDataPoint{EntityKey: key, MetricName: "psi_cpu", Value: node.PSI.CPUSomePct},
			aiops.MetricDataPoint{EntityKey: key, MetricName: "psi_memory", Value: node.PSI.MemSomePct},
			aiops.MetricDataPoint{EntityKey: key, MetricName: "psi_io", Value: node.PSI.IOSomePct},
		)
	}
	return points
}

// ==================== 确定性异常 ====================

// ExtractOTelDeterministicAnomalies 从 OTelSnapshot 提取确定性异常
// 独立于 Basic 层的 ExtractDeterministicAnomalies，由 engine.go 分别调用
func ExtractOTelDeterministicAnomalies(otel *cluster.OTelSnapshot) []*aiops.AnomalyResult {
	if otel == nil {
		return nil
	}

	now := time.Now().Unix()
	var results []*aiops.AnomalyResult

	// APM 确定性异常
	for _, svc := range otel.APMServices {
		key := aiops.ServiceKey(svc.Namespace, svc.Name, svc.Environment)
		errorRate := apmErrorRate(svc)

		// 高错误率：超过 15%，且失败够 aiops.MinFailures 个
		if apmErrorRateOver(svc) && !tooFewFailures(svc) {
			results = append(results, &aiops.AnomalyResult{
				EntityKey:    key,
				MetricName:   "apm_high_error_rate",
				CurrentValue: errorRate,
				Baseline:     apmErrorRateThreshold,
				Deviation:    (errorRate - apmErrorRateThreshold) / apmErrorRateThreshold * 10,
				Score:        apmErrorRateScore(errorRate),
				IsAnomaly:    true,
				DetectedAt:   now,
				Detail:       fmt.Sprintf("错误率 %.1f%%", errorRate*100),
			})
		}

		// 高 P99 延迟 > 5000ms
		if svc.P99Ms > apmP99LatencyThreshold {
			results = append(results, &aiops.AnomalyResult{
				EntityKey:    key,
				MetricName:   aiops.MetricAPMHighP99Latency,
				CurrentValue: svc.P99Ms,
				Baseline:     apmP99LatencyThreshold,
				Deviation:    (svc.P99Ms - apmP99LatencyThreshold) / apmP99LatencyThreshold * 10,
				Score:        apmP99Score(svc.P99Ms),
				IsAnomaly:    true,
				DetectedAt:   now,
				Detail:       fmt.Sprintf("P99 %.0fms", svc.P99Ms),
			})
		}
	}

	// 全局日志错误尖峰
	if otel.LogsSummary != nil {
		if errCount, ok := otel.LogsSummary.SeverityCounts["ERROR"]; ok && errCount > LogErrorSpikeCount {
			results = append(results, &aiops.AnomalyResult{
				EntityKey:    aiops.EntityKey("_cluster", "logs", "global"),
				MetricName:   aiops.MetricLogErrorSpike,
				CurrentValue: float64(errCount),
				Baseline:     LogErrorSpikeCount,
				Deviation:    float64(errCount-LogErrorSpikeCount) / LogErrorSpikeCount * 10,
				Score:        logErrorScore(errCount),
				IsAnomaly:    true,
				DetectedAt:   now,
				Detail:       fmt.Sprintf("ERROR 日志 %d 条", errCount),
			})
		}
	}

	return results
}

// apmErrorRateOver 错误率是否超过 apmErrorRatePercent。
// 有次数（请求数、错误数）且与成功率对得上时按次数做整数比较；没有次数（旧 Agent）或对不上时按成功率的万分位整数比较。
// 成功率是 Agent 四舍五入到四位的，1 - 成功率在浮点里会略大于门槛（3/20 得 0.150000…02），不能直接拿它比
func apmErrorRateOver(svc apm.APMService) bool {
	if svc.SpanCount > 0 && countsMatchRate(svc) {
		return svc.ErrorCount*100 > apmErrorRatePercent*svc.SpanCount
	}
	errorBasisPoints := 10000 - int64(math.Round(svc.SuccessRate*10000))
	return errorBasisPoints > apmErrorRatePercent*100
}

// apmErrorRate 错误率（0–1）：次数可信时按次数算，否则按成功率（Agent 四舍五入到四位，15001/100000 会显示成 0.15）。
// 基线、证据值、偏离都用它，与 apmErrorRateOver 的判定同一个取法
func apmErrorRate(svc apm.APMService) float64 {
	if svc.SpanCount > 0 && countsMatchRate(svc) {
		return float64(svc.ErrorCount) / float64(svc.SpanCount)
	}
	return 1 - svc.SuccessRate
}

// countsMatchRate 次数算出的成功率与上报的成功率（四舍五入到四位）一致：不一致说明次数不可信（缺字段）
func countsMatchRate(svc apm.APMService) bool {
	fromCounts := 1 - float64(svc.ErrorCount)/float64(svc.SpanCount)
	return math.Abs(fromCounts-svc.SuccessRate) <= 0.00005+1e-9
}

// ==================== 评分函数 ====================

// apmErrorRateScore error rate → 风险分数
func apmErrorRateScore(errorRate float64) float64 {
	switch {
	case errorRate >= 0.50:
		return 0.95
	case errorRate >= 0.30:
		return 0.85
	default:
		return 0.75
	}
}

// apmP99Score P99 延迟 → 风险分数
func apmP99Score(p99Ms float64) float64 {
	switch {
	case p99Ms >= 10000:
		return 0.90
	case p99Ms >= 7000:
		return 0.80
	default:
		return 0.75
	}
}

// logErrorScore 日志 ERROR 数 → 风险分数
func logErrorScore(count int64) float64 {
	switch {
	case count >= 2000:
		return 0.90
	case count >= 1000:
		return 0.80
	default:
		return 0.75
	}
}
