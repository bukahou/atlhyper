// slo_ingress_query.go 入口流量的统一指标名、标签，与按它们写的查询。

package query

import "fmt"

// ──────────────────────────────────────────────────────────────
// Ingress 契约 —— 与具体 ingress 实现解耦的唯一接口
// ──────────────────────────────────────────────────────────────
//
// 本文件的查询只允许出现下列契约名，不得出现任何 ingress 实现
// （Traefik / Envoy / Nginx / Cilium …）的指标名或 label 名。
// 实现差异一律由 Collector 的 transform 归一化处理。
//
// 历史教训：Ingress 一路曾直接查 traefik_service_requests_total +
// Attributes['code']，Traefik 从集群移除后 SLO 页长期空白且无人察觉；
// 而 Mesh 一路因为做了统一契约，Istio 装了又拆都未伤及代码。
// slo_test.go 的 TestIngressSQL_NoVendorNames 会强制守护这条边界。
const (
	metricIngressRequestTotal   = "ingress_request_total"
	metricIngressDurationBucket = "ingress_request_duration_bucket"

	// 契约 label
	labelNamespace   = "namespace"
	labelService     = "service"
	labelStatusClass = "status_class"
)

// labelInstance 上报实例标识（ResourceAttributes，非契约 label）。
//
// ingress 实现通常是 DaemonSet（每节点一个进程），每个进程维护自己的累积计数器。
// 跨时间做差之前必须先按实例分区，否则不同实例的计数序列交错排序，
// 每次切换实例都会产生一个巨大的假 delta。
//
// 2026-08-23 实测：两个 cilium-envoy 实例（计数器 12327 与 4556）混在一起，
// 5 分钟内真实 10 个请求被算成 238679，偏差 24000 倍；histogram 同样受害，
// 差值为负导致 P95 恒为 0。这与底层是哪个 ingress 实现无关 —— 任何多副本
// 实现都有这个问题，所以按实例分区是通用要求，不是 Cilium 特例。
const labelInstance = "service.instance.id"

// ⚠️ 单位约定：ingress_request_duration_bucket 的桶边界单位是【毫秒】。
//
// 契约本想统一为秒，但 OTTL 无法改写 histogram 的 ExplicitBounds 数组，
// Collector 侧做不了换算。若要求各实现自报单位，Agent 就得知道底下是谁 ——
// 那等于放弃抽象。因此契约直接规定桶为毫秒，由各实现在 Collector 侧对齐，
// Agent 一律按毫秒处理（正好是 IngressSLO.P*Ms 字段所需单位，无需换算）。

// isErrorStatusClass 判定某状态码类别是否计入 SLO 违约。
//
// 只有 5xx 计入：4xx 是客户端问题（参数错误、鉴权失败、请求不存在的资源），
// 属于业务正常流程，不构成服务质量违约。
func isErrorStatusClass(class string) bool {
	return class == "5"
}

// isClientErrorStatusClass 4xx：调用方的问题，不算违约，按时间的分布里单独画
func isClientErrorStatusClass(class string) bool {
	return class == "4"
}

// buildIngressCountQuery 构造请求计数查询。
//
// 三层：
//  1. 最内层按 {instance, namespace, service, status_class} 取相邻样本 —— 每个组合
//     是一条独立的累积计数器序列，混在一起做差会得到垃圾（见 labelInstance 注释）
//  2. 中间层对每条序列求 delta 之和。算法等价于 Prometheus rate() 的
//     counterCorrection：v[i] >= v[i-1] 取差值，否则视为 counter reset 取 v[i]
//  3. 最外层丢掉实例维度，按契约维度汇总 —— 调用方不该关心底下有几个副本
//
// 增量为 0 的行也交回（不加 HAVING delta > 0）：这段时间有样本、请求数没增加的后端由此与一个样本都没有的后端分开（见 SLOWindowCoverage）。
// 扫描与聚合不变，多出的行数不超过这段时间里出现过的 {namespace, service, status_class} 组合数
func buildIngressCountQuery(timeFilter string) string {
	return fmt.Sprintf(`
		SELECT ns, svc, class, sum(inst_delta) AS delta
		FROM (
		    SELECT ns, svc, class,
		           sum(if(Value >= prevValue, Value - prevValue, Value)) AS inst_delta
		    FROM (
		        SELECT ResourceAttributes['%s'] AS inst,
		               Attributes['%s'] AS ns,
		               Attributes['%s'] AS svc,
		               Attributes['%s'] AS class,
		               Value, TimeUnix,
		               lagInFrame(Value, 1, Value) OVER
		                   (PARTITION BY ResourceAttributes['%s'], Attributes['%s'],
		                                 Attributes['%s'], Attributes['%s']
		                    ORDER BY TimeUnix) AS prevValue
		        FROM otel_metrics_sum
		        WHERE MetricName = '%s'
		          %s
		    )
		    GROUP BY inst, ns, svc, class
		)
		GROUP BY ns, svc, class
	`, labelInstance, labelNamespace, labelService, labelStatusClass,
		labelInstance, labelNamespace, labelService, labelStatusClass,
		metricIngressRequestTotal, timeFilter)
}

// buildIngressSpanQuery 入口指标在这段时间里最早、最晚的样本与样本数（不分后端：看的是从什么时候开始收的）
func buildIngressSpanQuery(timeFilter string) string {
	return fmt.Sprintf(`
		SELECT min(TimeUnix), max(TimeUnix), count()
		FROM otel_metrics_sum
		WHERE MetricName = '%s'
		  %s`, metricIngressRequestTotal, timeFilter)
}

// buildIngressLatencyQuery 构造延迟直方图查询。
//
// argMax/argMin(BucketCounts) 取窗口内最新/最旧快照做差。**必须按实例分组**：
// 跨实例取 argMax/argMin 会拿到 A 的最新减 B 的最旧，差值可能为负，
// 结果是 P95 恒为 0。分组后每个实例一行，由 addHistogramDelta 在 Go 侧逐行累加。
func buildIngressLatencyQuery(timeFilter string) string {
	return fmt.Sprintf(`
		SELECT ResourceAttributes['%s'] AS inst,
		       Attributes['%s'] AS ns,
		       Attributes['%s'] AS svc,
		       argMax(ExplicitBounds, TimeUnix) AS bounds,
		       argMax(BucketCounts, TimeUnix) AS latest,
		       argMin(BucketCounts, TimeUnix) AS earliest,
		       argMax(Sum, TimeUnix) AS sumLatest,
		       argMin(Sum, TimeUnix) AS sumEarliest,
		       argMax(Count, TimeUnix) AS cntLatest,
		       argMin(Count, TimeUnix) AS cntEarliest
		FROM otel_metrics_histogram
		WHERE MetricName = '%s'
		  %s
		GROUP BY inst, ns, svc
		HAVING count() >= 2
	`, labelInstance, labelNamespace, labelService, metricIngressDurationBucket, timeFilter)
}

// buildIngressHistoryQuery 构造按时间桶聚合的历史查询。
//
// 前一个样本按整条计数器序列取（分区不带格）：相邻两个样本之间的增量记在后一个样本所在的格，
// 跨格的那一段也算进去 —— 各格相加等于整个窗口的计数（buildIngressCountQuery），按格分区会丢掉每格开头的那一段。
func buildIngressHistoryQuery(timeFilter string, bucketSec int64) string {
	return fmt.Sprintf(`
		SELECT ts, ns, svc, class, sum(inst_delta) AS delta
		FROM (
		    SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
		           inst, ns, svc, class,
		           sum(if(Value >= prevValue, Value - prevValue, Value)) AS inst_delta
		    FROM (
		        SELECT ResourceAttributes['%s'] AS inst,
		               Attributes['%s'] AS ns,
		               Attributes['%s'] AS svc,
		               Attributes['%s'] AS class,
		               Value, TimeUnix,
		               lagInFrame(Value, 1, Value) OVER
		                   (PARTITION BY ResourceAttributes['%s'], Attributes['%s'],
		                                 Attributes['%s'], Attributes['%s']
		                    ORDER BY TimeUnix) AS prevValue
		        FROM otel_metrics_sum
		        WHERE MetricName = '%s'
		          %s
		    )
		    GROUP BY ts, inst, ns, svc, class
		)
		GROUP BY ts, ns, svc, class
		HAVING delta > 0
		ORDER BY ts
	`, bucketSec,
		labelInstance, labelNamespace, labelService, labelStatusClass,
		labelInstance, labelNamespace, labelService, labelStatusClass,
		metricIngressRequestTotal, timeFilter)
}

// buildIngressSummaryQuery 构造概览用的服务数与总量查询。
func buildIngressSummaryQuery() string {
	return fmt.Sprintf(`
		SELECT uniqExact(concat(Attributes['%s'], '/', Attributes['%s'])) AS svc_count
		FROM otel_metrics_sum
		WHERE MetricName = '%s'
		  AND TimeUnix >= now() - INTERVAL 5 MINUTE
	`, labelNamespace, labelService, metricIngressRequestTotal)
}
