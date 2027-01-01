// middleware_calls.go 各服务连了哪几处数据库、缓存：链路里调用一侧的段，按调用方与它写的地址分。

package middleware

import (
	"context"
	"fmt"
	"strings"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	tracequery "AtlHyper/atlhyper_station/repository/ch/query/trace"
	"AtlHyper/common/logger"
	"AtlHyper/model/apm"
	"AtlHyper/model/middleware"
)

// maxMiddlewareCalls 一次最多几行（一个服务连一处一行）
const maxMiddlewareCalls = 2000

// middlewareCallsQuery 拓扑里数据库一个库名一个节点、不分地址；这里按地址分，一个服务连着两个 Redis 时各算各的
func middlewareCallsQuery(where []string) string {
	system, name := sqlpart.SpanAttrExpr(apm.AttrDBSystem), sqlpart.SpanAttrExpr(apm.AttrDBNamespace)
	where = append([]string{"SpanKind = " + apm.SQLSpanKindClient, system + " != ''"}, where...)
	return fmt.Sprintf(`
		SELECT ServiceName, %s AS ns, %s AS env, %s AS k8sNs, %s AS dbSystem, %s AS host, %s AS port,
		       arraySort(groupUniqArrayIf(%d)(%s, %s != '')) AS names,
		       count() AS calls,
		       countIf(StatusCode = %s) AS errs,
		       toFloat64(%s) AS estimated,
		       avg(Duration) / 1e6 AS avgMs,
		       quantile(0.95)(Duration) / 1e6 AS p95Ms
		FROM otel_traces
		WHERE %s
		GROUP BY ServiceName, ns, env, k8sNs, dbSystem, host, port
		ORDER BY calls DESC, ServiceName, ns, env, k8sNs, dbSystem, host, port
		LIMIT %d`,
		sqlpart.ServiceNamespaceExpr(""), sqlpart.EnvExpr(""), sqlpart.K8sNamespaceExpr(""), system, tracequery.PeerHostExpr(), tracequery.PeerPortExpr(),
		middleware.MaxCallNames, name, name, apm.SQLStatusCodeError, sqlpart.EstimatedCount(""), strings.Join(where, " AND "), maxMiddlewareCalls)
}

// RecentCalls 见 repository.MiddlewareRepository
func (r *middlewareRepository) RecentCalls(ctx context.Context) ([]middleware.Call, error) {
	where, args := tracequery.TraceTimeCondition("Timestamp", middleware.CallWindow, "", "")
	rows, err := r.client.Query(ctx, middlewareCallsQuery(where), args...)
	if err != nil {
		return nil, fmt.Errorf("查各服务连了哪几处数据库: %w", err)
	}
	defer rows.Close()
	out := []middleware.Call{}
	for rows.Next() {
		var c middleware.Call
		var count, errs uint64
		var estimated, avgMs, p95Ms float64
		if err := rows.Scan(&c.Service, &c.Namespace, &c.Environment, &c.K8sNamespace, &c.System, &c.Host, &c.Port, &c.Databases, &count, &errs, &estimated, &avgMs, &p95Ms); err != nil {
			return nil, err
		}
		c.Count, c.Errors, c.AvgMs, c.P95Ms = int64(count), int64(errs), sqlpart.RoundTo(avgMs, 2), sqlpart.RoundTo(p95Ms, 2)
		c.PerSecond = sqlpart.RoundRPS(max(float64(count), estimated) / middleware.CallWindow.Seconds())
		out = append(out, c)
	}
	if len(out) == maxMiddlewareCalls {
		logger.Warn("各服务连的数据库到了行数上限，调用少的没有取", "limit", maxMiddlewareCalls)
	}
	return out, rows.Err()
}
