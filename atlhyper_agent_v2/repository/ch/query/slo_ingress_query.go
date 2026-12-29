// slo_ingress_query.go 入口流量的统一指标名、标签，与按它们写的查询。

package query

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/cluster"
)

// ──────────────────────────────────────────────────────────────
// Ingress 契约 —— 与具体 ingress 实现解耦的唯一接口
// ──────────────────────────────────────────────────────────────
//
// 本文件的查询只允许出现下列契约名，不得出现任何 ingress 实现
// （Traefik / Envoy / Nginx / Cilium …）的指标名或 label 名。
// 实现差异一律由 Collector 的 transform 归一化处理。
//
// 直接查某一种入口的指标名，换一种入口之后 SLO 页就一直空着、没有报错。
// slo_test.go 的 TestIngressSQL_NoVendorNames 守着这条边界。
//
// 各标签的意思、哪一种入口怎么换成它，见 atlhyper_station/collectorconfig/ingress.go。
const (
	MetricIngressRequests = "ingress_request_total"
	MetricIngressTimeouts = "ingress_request_timeout_total"
	MetricIngressDuration = "ingress_request_duration_bucket"
	// MetricIngressSeen 这个实例抓到过：没有请求时别的几个都没有，靠它知道新出现的计数是从零开始数的
	MetricIngressSeen = "ingress_seen_total"
)

// 抓各种入口的任务名（会成为 service.name）：环境体检按它说抓到了哪一种
const (
	IngressJobNginx   = cluster.IngressNginx
	IngressJobTraefik = cluster.IngressTraefik
	IngressJobCilium  = cluster.IngressCilium
)

// 契约 label
const (
	labelNamespace   = "namespace"
	labelService     = "service"
	labelStatusClass = "status_class"
	labelPort        = "port"
	labelRoute       = "route"
)

// labelInstance 上报实例标识（ResourceAttributes，非契约 label）。
//
// 入口通常每节点一个或好几个副本，每个进程维护自己的累积计数器。
// 跨时间做差之前必须先按实例分区，否则不同实例的计数序列交错排序，每次切换实例都会产生一个巨大的假增量，
// 直方图的差值还会变负。这与底层是哪种入口无关。
const labelInstance = "service.instance.id"

// ⚠️ 单位约定：时长的桶边界与合计都是【毫秒】。各种入口自己的单位在采集那一侧换好，这里一律按毫秒取用。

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

// ingressSeries 一条累积计数器由这几个一起认：少一个，两条计数器会混在一起做差。
// 分组、分区、取列都从这里来
var ingressSeries = []struct{ column, name string }{
	{"ResourceAttributes['" + labelInstance + "']", "inst"},
	{"Attributes['" + labelNamespace + "']", "ns"},
	{"Attributes['" + labelService + "']", "svc"},
	{"Attributes['" + labelPort + "']", "port"},
	{"Attributes['" + labelRoute + "']", "route"},
}

// seriesColumns 「取值 AS 名字」；seriesNames 只有名字；seriesExprs 只有取值
func seriesColumns() string {
	parts := make([]string, len(ingressSeries))
	for i, s := range ingressSeries {
		parts[i] = s.column + " AS " + s.name
	}
	return strings.Join(parts, ", ")
}

func seriesNames() string {
	parts := make([]string, len(ingressSeries))
	for i, s := range ingressSeries {
		parts[i] = s.name
	}
	return strings.Join(parts, ", ")
}

func seriesExprs() string {
	parts := make([]string, len(ingressSeries))
	for i, s := range ingressSeries {
		parts[i] = s.column
	}
	return strings.Join(parts, ", ")
}

// ingressSeenQuery 各实例在这段时间里最早一次抓到是什么时候
func ingressSeenQuery(timeFilter string) string {
	return fmt.Sprintf(`
		    SELECT ResourceAttributes['%s'] AS inst, min(TimeUnix) AS seen_at
		    FROM otel_metrics_sum
		    WHERE MetricName IN ('%s', '%s')
		      %s
		    GROUP BY inst`, labelInstance, MetricIngressSeen, MetricIngressTimeouts, timeFilter)
}

// bornLater 这条计数器第一次出现时，那个实例早就在抓了：它是从零开始数的，第一份读数整个都是这段时间里来的。
// 入口的计数器大多是来了第一个请求才有，只算相邻两份之差的话，刚出现的那一批（多半正是头一批 5xx）就丢了。
// 实例自己也是这段时间里才抓到的，不知道之前数了多久，第一份只作底。
// 一次抓取的各个指标是同一个时刻、同一批写入，不会只到一半
const bornLater = "seen_at > toDateTime64(0, 9) AND first_at > seen_at + INTERVAL 1 SECOND"

// ingressIncrements 每条计数器（按 bucketSec 分格；0 = 不分）的增量：相邻样本之差的和，算法等价于 Prometheus rate() 的重启处理
// （v[i] >= v[i-1] 取差值，否则是重新数起，取 v[i]），再加上从零数起的第一份。
//
// 前一个样本按整条序列取（分区不带格）：跨格的那一段增量记在后一个样本所在的格，各格相加等于整个窗口的计数。
// timeFilter 出现两次：带占位符时参数要给两遍（见 twice）
func ingressIncrements(timeFilter string, bucketSec int64) string {
	slot, slotName := "", ""
	if bucketSec > 0 {
		slot = fmt.Sprintf("toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts, ", bucketSec)
		slotName = "ts, "
	}
	return fmt.Sprintf(`
		SELECT %[1]sns, svc, class, inst_delta + if(slot_first = first_at AND %[2]s, first_value, 0) AS increment
		FROM (
		    SELECT %[1]s%[3]s, class, inst_delta, slot_first, first_value,
		           min(slot_first) OVER (PARTITION BY %[3]s, class) AS first_at
		    FROM (
		        SELECT %[4]s%[3]s, class,
		               sum(if(Value >= prevValue, Value - prevValue, Value)) AS inst_delta,
		               min(TimeUnix) AS slot_first, argMin(Value, TimeUnix) AS first_value
		        FROM (
		            SELECT %[5]s, Attributes['%[6]s'] AS class, Value, TimeUnix,
		                   lagInFrame(Value, 1, Value) OVER
		                       (PARTITION BY %[7]s, Attributes['%[6]s'] ORDER BY TimeUnix) AS prevValue
		            FROM otel_metrics_sum
		            WHERE MetricName = '%[8]s'
		              %[9]s
		        )
		        GROUP BY %[1]s%[3]s, class
		    )
		) AS increments
		LEFT JOIN (%[10]s
		) AS instances USING (inst)`,
		slotName, bornLater, seriesNames(), slot, seriesColumns(), labelStatusClass, seriesExprs(), MetricIngressRequests, timeFilter,
		ingressSeenQuery(timeFilter))
}

// twice 时间条件带占位符时，参数给两遍（ingressIncrements、buildIngressLatencyQuery 里它出现两次）
func twice(args ...any) []any { return append(slices.Clone(args), args...) }

// buildIngressCountQuery 各后端、各类状态码在这段时间里的请求数。
//
// 增量为 0 的行也交回（不加 HAVING delta > 0）：这段时间有样本、请求数没增加的后端由此与一个样本都没有的后端分开（见 SLOWindowCoverage）。
func buildIngressCountQuery(timeFilter string) string {
	return fmt.Sprintf(`
		SELECT ns, svc, class, sum(increment) AS delta
		FROM (%s
		)
		GROUP BY ns, svc, class
	`, ingressIncrements(timeFilter, 0))
}

// IngressTotals 最近 since 里有样本的后端有几个、一共多少请求
func IngressTotals(ctx context.Context, client sdk.ClickHouseClient, since time.Duration) (backends int, requests float64, err error) {
	filter := fmt.Sprintf("AND TimeUnix >= now() - INTERVAL %d SECOND", sinceSeconds(since))
	err = client.QueryRow(ctx, buildIngressTotalsQuery(filter)).Scan(&backends, &requests)
	return backends, requests, err
}

func buildIngressTotalsQuery(timeFilter string) string {
	return fmt.Sprintf(`
		SELECT uniqExact(ns, svc), sum(increment)
		FROM (%s
		)
		WHERE svc != ''
	`, ingressIncrements(timeFilter, 0))
}

// buildIngressHistoryQuery 同一份请求数按时间分格；只要有增量的格
func buildIngressHistoryQuery(timeFilter string, bucketSec int64) string {
	return fmt.Sprintf(`
		SELECT ts, ns, svc, class, sum(increment) AS requests
		FROM (%s
		)
		GROUP BY ts, ns, svc, class
		HAVING requests > 0
		ORDER BY ts
	`, ingressIncrements(timeFilter, bucketSec))
}

// buildIngressSpanQuery 入口指标在这段时间里最早、最晚的样本与样本数（不分后端：看的是从什么时候开始收的）
func buildIngressSpanQuery(timeFilter string) string {
	return fmt.Sprintf(`
		SELECT min(TimeUnix), max(TimeUnix), count()
		FROM otel_metrics_sum
		WHERE MetricName = '%s'
		  %s`, MetricIngressRequests, timeFilter)
}

// bornSeriesQuery 从零开始数的那几条计数器（见 bornLater）与它们第一次出现的时刻
func bornSeriesQuery(timeFilter string) string {
	return fmt.Sprintf(`
		    SELECT %[1]s, first_at AS born_at
		    FROM (
		        SELECT %[1]s, first_at, min(any_at) OVER (PARTITION BY inst) AS seen_at
		        FROM (
		            SELECT %[2]s, minIf(TimeUnix, MetricName = '%[3]s') AS first_at, min(TimeUnix) AS any_at
		            FROM otel_metrics_sum
		            WHERE MetricName IN ('%[3]s', '%[4]s', '%[5]s')
		              %[6]s
		            GROUP BY %[1]s
		        )
		    )
		    WHERE %[7]s`, seriesNames(), seriesColumns(), MetricIngressRequests, MetricIngressSeen, MetricIngressTimeouts, timeFilter, bornLater)
}

// buildIngressLatencyQuery 各条计数器的耗时分布，按 bucketSec 分格，每格三份：最晚的、最早的、次数最多的，按时间排好。
// 相减由 readIngressHistograms 做。次数最多的那一份比最晚的多，是格里重新数起过，最多的就是重启之前的最后一份。
//
// 按桶的边界再分一次：客户把桶调细之后，同一个后端前后两种边界，混着做差没有意义。
//
// 是不是从零数起按请求数那一张表认（同一次抓取的两样是同一个时刻）：两张表各删各的旧数据，拿这张表里最早的一份去比，
// 会把刚删完旧数据之后剩下的第一份当成新出现的
func buildIngressLatencyQuery(timeFilter string, bucketSec int64) string {
	return fmt.Sprintf(`
		SELECT ts, %[1]s, bounds, latest, earliest, peak, sum_latest, sum_earliest, sum_peak, count_latest, count_earliest, count_peak,
		       toUInt8(born_at > toDateTime64(0, 9) AND abs(dateDiff('second', born_at, slot_first)) <= 1) AS born
		FROM (
		    SELECT toStartOfInterval(TimeUnix, INTERVAL %[2]d SECOND) AS ts, %[3]s, ExplicitBounds AS bounds,
		           argMax(BucketCounts, TimeUnix) AS latest, argMin(BucketCounts, TimeUnix) AS earliest, argMax(BucketCounts, Count) AS peak,
		           argMax(Sum, TimeUnix) AS sum_latest, argMin(Sum, TimeUnix) AS sum_earliest, argMax(Sum, Count) AS sum_peak,
		           argMax(Count, TimeUnix) AS count_latest, argMin(Count, TimeUnix) AS count_earliest, max(Count) AS count_peak,
		           min(TimeUnix) AS slot_first
		    FROM otel_metrics_histogram
		    WHERE MetricName = '%[4]s'
		      %[5]s
		    GROUP BY ts, %[1]s, bounds
		) AS histograms
		LEFT JOIN (%[6]s
		) AS starts USING (%[1]s)
		ORDER BY ts
	`, seriesNames(), bucketSec, seriesColumns(), MetricIngressDuration, timeFilter, bornSeriesQuery(timeFilter))
}

// latencySlot 整段合成一份分布时按多长分格：格越短，入口重启时丢的越少；最多 60 格
func latencySlot(windowSec int64) int64 { return max(60, windowSec/60) }
