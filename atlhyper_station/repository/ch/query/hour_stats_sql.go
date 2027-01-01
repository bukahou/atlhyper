// hour_stats_sql.go 按整点小时算统计的各条语句。改了要给 apm.HourStatsScheme / log.HourStatsScheme 加一（hour_stats_scheme_test.go）。

package query

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/model_v3/apm"
)

// hourCol 一行落在哪个整点（从纪元算起的整小时，与时区无关）
const hourCol = "toStartOfInterval(Timestamp, INTERVAL 3600 SECOND) AS hour"

// requestStatsCols 一组请求的可相加的统计（apm.RequestStats 的次序）：次数、出错、时长之和、最短、最长、耗时分布的格号与个数、估计一共几个
func requestStatsCols(failed string) string {
	latency := "sumMap([" + apm.SQLLatencyBucket + "], [toUInt64(1)])"
	return strings.Join([]string{
		"count() AS n", "countIf(" + failed + ") AS errs",
		"toUInt64(sum(Duration)) AS sumNs", "toUInt64(min(Duration)) AS minNs", "toUInt64(max(Duration)) AS maxNs",
		"tupleElement(" + latency + ", 1) AS latencyBuckets", "tupleElement(" + latency + ", 2) AS latencyCounts",
		estimatedCount("") + " AS estimated",
	}, ",\n\t\t       ")
}

func hourServicesSQL(where string) string {
	return fmt.Sprintf(`
		SELECT %s, ServiceName, %s AS ns, %s AS env,
		       %s,
		       anyLast(%s) AS workload, anyLast(%s) AS k8sNs, anyLast(%s) AS workloadRef, anyLast(%s) AS pod,
		       max(Timestamp) AS latestSpan, maxIf(Timestamp, Duration > %d) AS latestSlow
		FROM otel_traces
		WHERE SpanKind = %s AND %s
		GROUP BY hour, ServiceName, ns, env
		LIMIT %d`,
		hourCol, serviceNamespaceExpr(""), envExpr(""), requestStatsCols(serverFailureCond()),
		resourceAttrExpr("", apm.ResAttrK8sDeployment), k8sNamespaceExpr(""), workloadRefExpr(), resourceAttrExpr("", apm.ResAttrK8sPod),
		int64(apm.HighP99LatencyMs*time.Millisecond), apm.SQLSpanKindServer, where, maxHourRows)
}

func hourOperationsSQL(where string) string {
	return fmt.Sprintf(`
		SELECT %s, ServiceName, %s AS ns, %s AS env, %s AS operation,
		       %s
		FROM otel_traces
		WHERE SpanKind = %s AND %s
		GROUP BY hour, ServiceName, ns, env, operation
		LIMIT %d`,
		hourCol, serviceNamespaceExpr(""), envExpr(""), operationExpr(), requestStatsCols(serverFailureCond()), apm.SQLSpanKindServer, where, maxHourRows)
}

// hourEdgesSQL 服务之间的调用，数取被调方的段、按它落在哪个小时算。两边先各自只留要用的几列再对：
// 对的时候整张右边都在内存里，不带着整份资源属性
func hourEdgesSQL(childWhere, parentWhere string) string {
	return fmt.Sprintf(`
		SELECT hour, srcNs, srcName, srcEnv, dstNs, dstName, dstEnv,
		       %s
		FROM (
			SELECT %s, TraceId, ParentSpanId, ServiceName AS dstName, %s AS dstNs, %s AS dstEnv, Duration, StatusCode, TraceState
			FROM otel_traces
			WHERE ParentSpanId != '' AND %s
		) AS child
		INNER JOIN (
			SELECT TraceId, SpanId, ServiceName AS srcName, %s AS srcNs, %s AS srcEnv
			FROM otel_traces
			WHERE %s
		) AS parent ON child.TraceId = parent.TraceId AND child.ParentSpanId = parent.SpanId
		WHERE srcName != dstName
		GROUP BY hour, srcNs, srcName, srcEnv, dstNs, dstName, dstEnv
		LIMIT %d`,
		requestStatsCols("StatusCode = "+apm.SQLStatusCodeError),
		hourCol, serviceNamespaceExpr(""), envExpr(""), childWhere,
		serviceNamespaceExpr(""), envExpr(""), parentWhere, maxHourRows)
}

// hourClientsSQL 调用一侧的段，分组与 topologyClientQuery 相同
func hourClientsSQL(where string) string {
	return fmt.Sprintf(`
		SELECT %s, %s,
		       %s,
		       countIf(StatusCode = %s) AS errAll
		FROM otel_traces
		WHERE SpanKind = %s AND %s
		GROUP BY hour, %s
		LIMIT %d`,
		hourCol, clientCallCols(), requestStatsCols(serverFailureCond()), apm.SQLStatusCodeError,
		apm.SQLSpanKindClient, where, clientCallKeys, maxHourRows)
}

func hourCountsSQL(table, where string) string {
	return fmt.Sprintf(`
		SELECT %s, count() AS n
		FROM %s
		WHERE %s
		GROUP BY hour
		LIMIT %d`, hourCol, table, where, maxHourRows)
}

func hourLogLevelsSQL(where string) string {
	return fmt.Sprintf(`
		SELECT %s, ServiceName, %s AS ns, %s AS env, SeverityText AS severity, count() AS n
		FROM otel_logs
		WHERE %s
		GROUP BY hour, ServiceName, ns, env, severity
		LIMIT %d`, hourCol, serviceNamespaceExpr(""), envExpr(""), where, maxHourRows)
}
