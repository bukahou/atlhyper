// trace_error_groups_sql.go 错误合并的各条查询：分组、按格、样例、过去几天、请求数、维度。

package query

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
)

// errorGroupStep 分桶的宽度：一个窗口大约 60 个桶
func errorGroupStep(window time.Duration) int {
	switch {
	case window <= time.Hour:
		return 60
	case window <= 6*time.Hour:
		return 300
	case window <= 24*time.Hour:
		return 1800
	default:
		return 3 * 3600
	}
}

// errorKeyConds 按命名空间、环境、操作筛；Group 时再按类型（typeExpr）与对端精确到一种（对端可以是空串）
func errorKeyConds(q repository.ErrorGroupsQuery, typeExpr string, conds []string, args []any) ([]string, []any) {
	if q.Namespace != "" {
		conds = append(conds, serviceNamespaceExpr("")+" = ?")
		args = append(args, q.Namespace)
	}
	if q.Env != nil {
		conds = append(conds, envExpr("")+" = ?")
		args = append(args, *q.Env)
	}
	if q.Operation != "" {
		conds = append(conds, operationExpr()+" = ?")
		args = append(args, q.Operation)
	}
	if q.Group {
		conds = append(conds, typeExpr+" = ?", peerExpr()+" = ?", errorClassExpr()+" = ?")
		args = append(args, q.ErrorType, q.Peer, q.Class)
	}
	return conds, args
}

// errorGroupsSQL 分组计数；from_logs = 错误类型来自同一段日志记录的段数（typeFromLogsExpr）
func errorGroupsSQL(e errorSQL) string {
	return `
		SELECT ` + errorKeyCols(e.typeExpr) + `,
		       count() AS n, uniqExact(TraceId) AS traces,
		       min(Timestamp) AS first_at, max(Timestamp) AS last_at,
		       toInt32OrZero(topKIf(1)(` + httpStatusExpr() + `, ` + httpStatusExpr() + ` != '')[1]) AS status,
		       anyIf(` + spanAttrExpr(apm.AttrHTTPMethod) + `, ` + spanAttrExpr(apm.AttrHTTPMethod) + ` != '') AS method,
		       ` + typeFromLogsExpr + ` AS from_logs
		FROM ` + e.from + `
		WHERE ` + e.where + `
		GROUP BY ` + errorGroupByCol + `
		ORDER BY n DESC
		LIMIT ?
	`
}

func errorSeriesSQL(e errorSQL, step int) string {
	return fmt.Sprintf(`
		SELECT %s,
		       toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket, count() AS n
		FROM %s
		WHERE %s
		GROUP BY %s, bucket
		LIMIT %d
	`, errorKeyCols(e.typeExpr), step, e.from, e.where, errorGroupByCol, errorSeriesRowLimit)
}

// errorSamplesSQL 每种取最近的几条，带堆栈的排前面
func errorSamplesSQL(e errorSQL, perGroup int) string {
	return fmt.Sprintf(`
		SELECT %s,
		       TraceId, SpanId, Timestamp, Duration,
		       %s AS pod,
		       %s AS msg, %s AS stack, toInt32OrZero(%s) AS status,
		       %s AS src, %s AS code_file, toInt32OrZero(%s) AS code_line, %s AS code_func,
		       %s AS span_code_file, toInt32OrZero(%s) AS span_code_line, %s AS span_code_func, %s AS route,
		       %s AS version
		FROM %s
		WHERE %s
		ORDER BY (stack != '') DESC, Timestamp DESC
		LIMIT %d BY %s
		LIMIT %d
	`, errorKeyCols(e.typeExpr), resourceAttrExpr("", apm.ResAttrK8sPod), errorMsgExpr, errorStackExpr, httpStatusExpr(),
		errorSourceExpr, logFileCol, logLineCol, logFuncCol,
		spanAttrExpr(apm.AttrCodeFilePath), spanAttrExpr(apm.AttrCodeLineNumber), codeFunctionExpr("SpanAttributes"), spanAttrExpr(apm.AttrHTTPRoute),
		resourceAttrExpr("", apm.ResAttrServiceVersion),
		e.from, e.where, perGroup, errorGroupByCol, errorSampleRowLimit)
}

// errorBaselineSQL 过去 days 天的同一时段（每天一段 [from-d天, to-d天)）；日志子查询按同样几段取、只取 services 的
func errorBaselineSQL(q repository.ErrorGroupsQuery, from, to time.Time, days int, services []string) (string, []any) {
	ranges := make([]timeRange, 0, days)
	for d := 1; d <= days; d++ {
		shift := time.Duration(d) * 24 * time.Hour
		ranges = append(ranges, timeRange{from.Add(-shift), to.Add(-shift)})
	}
	sc := newErrorScope(q, ranges...)
	sc.services = services
	e := sc.build()
	return fmt.Sprintf(`
		SELECT %s, count() AS n
		FROM %s
		WHERE %s
		GROUP BY %s
		LIMIT %d
	`, errorKeyCols(e.typeExpr), e.from, e.where, errorGroupByCol, errorBaselineRowLimit), e.args
}

// errorRequestsSQL 各服务（服务名、命名空间、环境）的入口请求数
func errorRequestsSQL() string {
	return fmt.Sprintf(`
		SELECT ServiceName, %s AS ns, %s AS env, count() AS n
		FROM otel_traces
		WHERE SpanKind = %s AND Timestamp >= ? AND Timestamp < ?
		GROUP BY ServiceName, ns, env
		LIMIT %d
	`, serviceNamespaceExpr(""), envExpr(""), apm.SQLSpanKindServer, errorRequestsRowLimit)
}

// errorDimensionsSQL 出错的 span 在 Pod / 版本 / 节点上的分布（只在查单个分组时用；按错误类型筛，所以也要同一段日志里的异常）
func errorDimensionsSQL(e errorSQL) string {
	return fmt.Sprintf(`
		SELECT f, v, count() AS n
		FROM (
			SELECT arrayJoin([('%s', %s), ('%s', %s), ('%s', %s)]) AS fv,
			       fv.1 AS f, fv.2 AS v
			FROM %s
			WHERE %s
		)
		WHERE v != ''
		GROUP BY f, v
		ORDER BY n DESC
		LIMIT %d BY f
		LIMIT %d
	`, apm.ErrorDimPod, resourceAttrExpr("", apm.ResAttrK8sPod), apm.ErrorDimVersion, resourceAttrExpr("", apm.ResAttrServiceVersion),
		apm.ErrorDimNode, resourceAttrExpr("", apm.ResAttrK8sNode),
		e.from, e.where, errorDimensionsPerField, errorDimensionsRowLimit)
}
