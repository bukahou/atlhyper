// container_throttling.go 各容器被限流（CPU 用完了上限那一份、停下来等）的情况。
//
// 库里是累计值（见 common/metricnames/kubelet.go）：一段时间里的量 = 最大减最小。容器重启后从 0 重新数，所以先按每一次运行各算各的再相加。
package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/metrics"
)

// throttlingLimit 结果最多几行（Pod × 容器），与容量的实际用量同一个上限
const throttlingLimit = capacityUsageLimit

// throttlingQuery where 是时间与要哪些 Pod 的条件。
// 只有一个点的那次运行不要：说不出过了几段。ServiceName 是排序键的第一列，写明是空的就只读这几个指标的那一小块
func throttlingQuery(where string) string {
	grown := func(metric string) string {
		return "maxIf(Value, MetricName = '" + metric + "') - minIf(Value, MetricName = '" + metric + "')"
	}
	return `
		SELECT ns, pod, ctr, sum(run_periods) AS periods, sum(run_throttled) AS throttled, sum(run_stopped) / 1e9 AS seconds
		FROM (
			SELECT ResourceAttributes['` + metricnames.KubeletAttrNamespace + `'] AS ns,
			       ` + podNameExpr + ` AS pod,
			       ResourceAttributes['` + metricnames.KubeletAttrContainer + `'] AS ctr,
			       Attributes['` + metricnames.KubeletAttrContainerID + `'] AS run,
			       ` + grown(metricnames.KubeletThrottlePeriods) + ` AS run_periods,
			       ` + grown(metricnames.KubeletThrottledPeriods) + ` AS run_throttled,
			       ` + grown(metricnames.KubeletThrottledTime) + ` AS run_stopped,
			       uniqExact(TimeUnix) AS samples
			FROM otel_metrics_sum
			WHERE ServiceName = ''
			  AND MetricName IN ('` + metricnames.KubeletThrottlePeriods + `', '` + metricnames.KubeletThrottledPeriods + `', '` + metricnames.KubeletThrottledTime + `')
			  AND ` + where + `
			GROUP BY ns, pod, ctr, run
			HAVING samples > 1
		)
		GROUP BY ns, pod, ctr
		ORDER BY ns, pod, ctr
		LIMIT ` + fmt.Sprint(throttlingLimit)
}

func queryThrottling(ctx context.Context, client sdk.ClickHouseClient, where string, args ...any) ([]metrics.ContainerThrottling, error) {
	rows, err := client.Query(ctx, throttlingQuery(where), args...)
	if err != nil {
		return nil, fmt.Errorf("查容器被限流的情况: %w", err)
	}
	defer rows.Close()
	out := []metrics.ContainerThrottling{}
	for rows.Next() {
		var c metrics.ContainerThrottling
		if err := rows.Scan(&c.Namespace, &c.Pod, &c.Container, &c.Periods, &c.ThrottledPeriods, &c.ThrottledSeconds); err != nil {
			return nil, fmt.Errorf("读容器被限流的情况: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// addThrottling CPU 曲线带上同一段时间、同一批 Pod 里各容器被限流的情况；没查到时曲线照给，说是没查到
func (r *podSeriesRepository) addThrottling(ctx context.Context, f podSeriesFilter, series *metrics.PodSeries) {
	podCond, podArgs, err := f.podCondition()
	if err == nil {
		where := "ResourceAttributes['" + metricnames.KubeletAttrNamespace + "'] = ? AND TimeUnix >= ? AND TimeUnix < ? AND " + podCond
		series.Throttling, err = queryThrottling(ctx, r.client, where, append([]any{f.namespace, f.start, f.end}, podArgs...)...)
	}
	if err != nil {
		series.Throttling, series.ThrottlingFailed = nil, true
		logger.Warn("CPU 曲线没带上被限流的情况", "namespace", f.namespace, "err", err)
	}
}

// usageThrottlingWindow 容量的实际用量看最近几天，被限流的只看最近一天：点多（每个容器每分钟三个），一天已经包括忙的时候
const usageThrottlingWindow = 24 * time.Hour

// addUsageThrottling 各容器的实际用量带上最近一天被限流的情况；没查到时用量照给
func (r *capacityRepository) addUsageThrottling(ctx context.Context, usage []metrics.ContainerUsage) {
	throttled, err := queryThrottling(ctx, r.client, "TimeUnix >= now() - INTERVAL ? SECOND", sqlpart.SinceSeconds(usageThrottlingWindow))
	if err != nil {
		logger.Warn("容量的实际用量没带上被限流的情况", "err", err)
		return
	}
	byContainer := make(map[[3]string]*metrics.ContainerThrottling, len(throttled))
	for i := range throttled {
		t := &throttled[i]
		byContainer[[3]string{t.Namespace, t.Pod, t.Container}] = t
	}
	for i := range usage {
		usage[i].Throttling = byContainer[[3]string{usage[i].Namespace, usage[i].Pod, usage[i].Container}]
	}
}
