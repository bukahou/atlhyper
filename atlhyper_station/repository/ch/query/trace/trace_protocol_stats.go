// trace_protocol_stats.go 一个服务的 HTTP 状态码分布与数据库操作统计。

package trace

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// HTTP 状态码分布、数据库操作统计一次最多几行
const (
	maxHTTPStatsRows = 2000
	maxDBStatsRows   = 2000
)

// httpStatsQuery 一个服务收到的请求按状态码、方法、操作名计数
func httpStatsQuery(whereClause string) string {
	return fmt.Sprintf(`
		SELECT toInt32OrZero(`+httpStatusExpr()+`) AS statusCode,
		       `+sqlpart.SpanAttrExpr(apm.AttrHTTPMethod)+` AS method,
		       `+OperationExpr()+` AS operation,
		       `+sqlpart.EstimatedRows()+` AS cnt
		FROM otel_traces
		WHERE %s
		GROUP BY statusCode, method, operation
		ORDER BY statusCode, method, operation
		LIMIT %d
	`, whereClause, maxHTTPStatsRows)
}

// dbStatsQuery 一个服务调数据库按系统、库、操作、表统计
func dbStatsQuery(whereClause string) string {
	return fmt.Sprintf(`
		SELECT `+sqlpart.SpanAttrExpr(apm.AttrDBSystem)+` AS dbSystem,
		       `+sqlpart.SpanAttrExpr(apm.AttrDBNamespace)+` AS dbName,
		       `+sqlpart.SpanAttrExpr(apm.AttrDBOperation)+` AS operation,
		       `+sqlpart.SpanAttrExpr(apm.AttrDBCollection)+` AS tableName,
		       `+sqlpart.EstimatedRows()+` AS callCount,
		       avg(Duration) / 1e6 AS avgMs,
		       quantile(0.99)(Duration) / 1e6 AS p99Ms,
		       countIf(StatusCode = `+apm.SQLStatusCodeError+`) / count() AS errorRate
		FROM otel_traces
		WHERE %s
		GROUP BY dbSystem, dbName, operation, tableName
		ORDER BY callCount DESC
		LIMIT %d
	`, whereClause, maxDBStatsRows)
}

// GetHTTPStats 获取 HTTP 状态码分布
func (r *traceRepository) GetHTTPStats(ctx context.Context, service string, scope apm.ServiceScope, since time.Duration, startTime, endTime string) ([]apm.HTTPStats, error) {
	skips := sqlpart.NewScanSkips("GetHTTPStats")
	defer skips.Report()
	timeConds, timeArgs := TraceTimeCondition("Timestamp", since, startTime, endTime)

	svcConds, args := serviceCond(service, scope)
	whereClause := strings.Join(append([]string{"SpanKind = " + apm.SQLSpanKindServer, httpStatusExpr() + " != ''"}, append(svcConds, timeConds...)...), " AND ")
	args = append(args, timeArgs...)
	query := httpStatsQuery(whereClause)
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get http stats: %w", err)
	}
	defer rows.Close()

	var result []apm.HTTPStats
	for rows.Next() {
		var s apm.HTTPStats
		if err := rows.Scan(&s.StatusCode, &s.Method, &s.Operation, &s.Count); err != nil {
			skips.Add(err)
			continue
		}
		result = append(result, s)
	}
	if result == nil {
		result = []apm.HTTPStats{}
	}
	return result, rows.Err()
}

// GetDBStats 获取数据库操作统计
func (r *traceRepository) GetDBStats(ctx context.Context, service string, scope apm.ServiceScope, since time.Duration, startTime, endTime string) ([]apm.DBOperationStats, error) {
	skips := sqlpart.NewScanSkips("GetDBStats")
	defer skips.Report()
	timeConds, timeArgs := TraceTimeCondition("Timestamp", since, startTime, endTime)

	svcConds, args := serviceCond(service, scope)
	whereClause := strings.Join(append([]string{"SpanKind = " + apm.SQLSpanKindClient, sqlpart.SpanAttrExpr(apm.AttrDBSystem) + " != ''"}, append(svcConds, timeConds...)...), " AND ")
	args = append(args, timeArgs...)
	query := dbStatsQuery(whereClause)
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get db stats: %w", err)
	}
	defer rows.Close()

	var result []apm.DBOperationStats
	for rows.Next() {
		var s apm.DBOperationStats
		if err := rows.Scan(&s.DBSystem, &s.DBName, &s.Operation, &s.Table, &s.CallCount, &s.AvgMs, &s.P99Ms, &s.ErrorRate); err != nil {
			skips.Add(err)
			continue
		}
		s.AvgMs = sqlpart.RoundTo(s.AvgMs, 2)
		s.P99Ms = sqlpart.RoundTo(s.P99Ms, 2)
		s.ErrorRate = sqlpart.RoundTo(s.ErrorRate, 4)
		result = append(result, s)
	}
	if result == nil {
		result = []apm.DBOperationStats{}
	}
	return result, rows.Err()
}
