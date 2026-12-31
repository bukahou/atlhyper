// middleware.go 采集器收来的中间件指标：每个 Pod 每条序列最后是多少、这几分钟涨了多少。收哪几个见 model_v3/middleware/metrics.go。

package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/middleware"
)

const (
	// middlewareWindow 回看多久：60 秒收一次，算得出每秒多少，断了几分钟也说得出最后一次是什么时候
	middlewareWindow = 10 * time.Minute
	// maxMiddlewareSeries 一次最多读多少条：一个 TiDB 约二十条，一个 Redis 九条
	maxMiddlewareSeries = 20000
)

// middlewareLabel 分成几条的按哪一项分：TiDB 的种类与结果、MySQL 的种类与状态、PostgreSQL 的库（新的接收器写在点上，旧的写在来源上）
const middlewareLabel = "coalesce(nullIf(Attributes['type'], ''), nullIf(Attributes['result'], ''), nullIf(Attributes['kind'], ''), nullIf(Attributes['status'], ''), " +
	"nullIf(ResourceAttributes['postgresql.database.name'], ''), nullIf(Attributes['db.namespace'], ''), '')"

type middlewareRepository struct{ client sdk.ClickHouseClient }

// NewMiddlewareRepository 创建中间件指标的查询仓库
func NewMiddlewareRepository(client sdk.ClickHouseClient) repository.MiddlewareRepository {
	return &middlewareRepository{client: client}
}

// middlewareQuery 累计值按相邻两点相加：变小是重启过，从 0 接着算
var middlewareQuery = func() string {
	from := func(table, metric, value string) string {
		return fmt.Sprintf(`SELECT ResourceAttributes['k8s.namespace.name'] AS ns, ResourceAttributes['k8s.pod.name'] AS pod, %s AS metric,
			       %s AS label, toUnixTimestamp64Milli(TimeUnix) AS t, toFloat64(%s) AS v
			FROM %s WHERE ServiceName = '%s' AND TimeUnix >= now() - INTERVAL %d SECOND`, metric, middlewareLabel, value, table, middleware.JobName, int64(middlewareWindow/time.Second))
	}
	return fmt.Sprintf(`
		SELECT ns, pod, metric, label, points[-1].2 AS last, points[-1].1 AS at,
		       arraySum(arrayMap((a, b) -> if(b.2 >= a.2, b.2 - a.2, b.2), arrayPopBack(points), arrayPopFront(points))) AS grown, points[-1].1 - points[1].1 AS over
		FROM (
			SELECT ns, pod, metric, label, arraySort(groupArray((t, v))) AS points
			FROM (
			%s
			UNION ALL %s
			UNION ALL %s
			UNION ALL %s
			)
			WHERE pod != ''
			GROUP BY ns, pod, metric, label
		)
		ORDER BY ns, pod, metric, label
		LIMIT %d`,
		from("otel_metrics_gauge", "MetricName", "Value"), from("otel_metrics_sum", "MetricName", "Value"),
		from("otel_metrics_histogram", "concat(MetricName, '_count')", "Count"), from("otel_metrics_histogram", "concat(MetricName, '_sum')", "Sum"), maxMiddlewareSeries)
}()

// RecentSamples 见 repository.MiddlewareRepository
func (r *middlewareRepository) RecentSamples(ctx context.Context) (map[middleware.PodRef][]middleware.Sample, error) {
	rows, err := r.client.Query(ctx, middlewareQuery)
	if err != nil {
		return nil, fmt.Errorf("查中间件的指标: %w", err)
	}
	defer rows.Close()
	out := map[middleware.PodRef][]middleware.Sample{}
	for rows.Next() {
		var pod middleware.PodRef
		var s middleware.Sample
		var at, over int64
		if err := rows.Scan(&pod.Namespace, &pod.Name, &s.Metric, &s.Label, &s.Last, &at, &s.Grown, &over); err != nil {
			return nil, err
		}
		s.At, s.Over = time.UnixMilli(at).UTC(), time.Duration(over)*time.Millisecond
		out[pod] = append(out[pod], s)
	}
	return out, rows.Err()
}
