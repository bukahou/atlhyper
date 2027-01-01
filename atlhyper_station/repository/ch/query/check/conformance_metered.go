package check

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/common/logger"
	"AtlHyper/model/apm"
)

// conformance_metered.go 应用自己的请求指标与收到的链路对一对，看是不是只送来了一部分（apm.MeteredRequests）。
// 按接口（http.route）对：只看两边都有的，应用有意不给链路的接口（静态文件之类）不算进来。健康检查两边都不会有，它不进链路。

// meteredRowLimit 每条查询最多几行（服务 × 接口）
const meteredRowLimit = 5000

// meteredRequestsQuery 各服务各接口的请求指标数到几个。累计的取这段时间里最后减最先（各个 Pod、重启过的按起点分开，各算各的），
// 增量的相加；两头各少算不到一个上报间隔，所以只会偏少。
// 两边先各自换成有符号的：无符号的相加与相减类型不一样，24.8 不肯放进同一个 if，整条查询失败
func meteredRequestsQuery(services int) string {
	names := make([]string, len(apm.RequestDurationMetrics))
	for i, n := range apm.RequestDurationMetrics {
		names[i] = sqlpart.SQLString(n)
	}
	route := "Attributes[" + sqlpart.SQLString(apm.AttrHTTPRoute.Name) + "]"
	return fmt.Sprintf(`
		SELECT ServiceName, ns, env, MetricName, route, toInt64(sum(requests)) AS total
		FROM (
			SELECT ServiceName, %s AS ns, %s AS env, MetricName, %s AS route,
			       if(any(AggregationTemporality) = 1, toInt64(sum(Count)), toInt64(max(Count)) - toInt64(min(Count))) AS requests
			FROM otel_metrics_histogram
			WHERE MetricName IN (%s) AND TimeUnix >= ? AND TimeUnix < ? AND ServiceName IN (%s) AND route != ''
			GROUP BY ServiceName, ns, env, MetricName, route, %s, %s, StartTimeUnix
		)
		GROUP BY ServiceName, ns, env, MetricName, route
		LIMIT %d`, sqlpart.ServiceNamespaceExpr(""), sqlpart.EnvExpr(""), route, strings.Join(names, ", "), sqlpart.Placeholders(services), sqlpart.InstanceExpr(), sqlpart.RuntimeSeriesKey, meteredRowLimit)
}

// tracedRequestsQuery 同样这些服务各接口收到几段
func tracedRequestsQuery(services int) string {
	return fmt.Sprintf(`
		SELECT ServiceName, %s AS ns, %s AS env, %s AS route, toInt64(count()) AS spans
		FROM otel_traces
		WHERE SpanKind = %s AND Timestamp >= ? AND Timestamp < ? AND ServiceName IN (%s) AND route != ''
		GROUP BY ServiceName, ns, env, route
		LIMIT %d`, sqlpart.ServiceNamespaceExpr(""), sqlpart.EnvExpr(""), sqlpart.SpanAttrExpr(apm.AttrHTTPRoute), apm.SQLSpanKindServer, sqlpart.Placeholders(services), meteredRowLimit)
}

type meteredRoute struct {
	conformanceKey
	route string
}

// attachMetered 补上应用自己数的请求，返回 all（byKey 指着它里面的各份）。报了请求指标的服务才查；查不到只是少了这一样，别的照给
func (r *conformanceRepository) attachMetered(ctx context.Context, from, to time.Time, byKey map[conformanceKey]*apm.ServiceConformance, all []apm.ServiceConformance) []apm.ServiceConformance {
	var names []string
	for k, s := range byKey {
		if !slices.Contains(names, k.name) && slices.ContainsFunc(s.Metrics, func(m apm.ConformanceMetric) bool {
			return m.Type == apm.MetricTypeHistogram && slices.Contains(apm.RequestDurationMetrics, m.Name)
		}) {
			names = append(names, k.name)
		}
	}
	if len(names) == 0 {
		return all
	}
	slices.Sort(names)
	args := conformanceArgs(from, to, names, 1)
	metered, spans := map[meteredRoute]int64{}, map[meteredRoute]int64{}
	err := r.eachRoute(ctx, meteredRequestsQuery(len(names)), args, func(scan func(...any) error) error {
		var k meteredRoute
		var metric string
		var n int64
		if err := scan(&k.name, &k.namespace, &k.env, &metric, &k.route, &n); err != nil {
			return err
		}
		metered[k] = max(metered[k], n) // 新旧两个名字都报的是同样这些请求
		return nil
	})
	if err == nil {
		err = r.eachRoute(ctx, tracedRequestsQuery(len(names)), args, func(scan func(...any) error) error {
			var k meteredRoute
			var n int64
			if err := scan(&k.name, &k.namespace, &k.env, &k.route, &n); err != nil {
				return err
			}
			spans[k] = n
			return nil
		})
	}
	if err != nil {
		logger.Warn("[接入体检] 应用自己数的请求没有对上链路", "err", err)
		return all
	}
	for k, n := range metered {
		s := byKey[k.conformanceKey]
		if s == nil || spans[k] == 0 { // 链路里没有的接口：应用有意不给，不是采样
			continue
		}
		if s.Metered == nil {
			s.Metered = &apm.MeteredRequests{}
		}
		s.Metered.Requests, s.Metered.Spans = s.Metered.Requests+n, s.Metered.Spans+spans[k]
	}
	return all
}

func (r *conformanceRepository) eachRoute(ctx context.Context, query string, args []any, one func(scan func(...any) error) error) error {
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := one(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}
