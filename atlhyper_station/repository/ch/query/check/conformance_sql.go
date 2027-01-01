package check

import (
	"fmt"
	"strings"

	logquery "AtlHyper/atlhyper_station/repository/ch/query/log"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// conformanceTraceQuery 每个服务每种段：段数、出错的段数、带异常事件的段数、带版本的段数与其中版本等于镜像标签的、资源属性与段属性的键；
// oneService 时只查一个服务名（立刻重查用；ServiceName 在采集器建的表的排序键里）
func conformanceTraceQuery(oneService bool) string {
	service := "ServiceName != ''"
	if oneService {
		service = "ServiceName = ?"
	}
	ver := sqlpart.ResourceAttrExpr("", apm.ResAttrServiceVersion)
	tag := sqlpart.ResourceAttrExpr("", apm.ResAttrContainerImageTag)
	values := func(a apm.ResourceAttr) string {
		e := sqlpart.ResourceAttrExpr("", a)
		return fmt.Sprintf("groupUniqArrayIf(%d)(%s, %s != '')", apm.ConformanceValuesLimit, e, e)
	}
	return fmt.Sprintf(`
		SELECT ServiceName, %s AS ns, %s AS env, SpanKind,
		       count() AS spans,
		       countIf(StatusCode = %s) AS errs,
		       countIf(has(Events.Name, %s)) AS exc,
		       countIf(%s != '') AS ver,
		       countIf(%s != '' AND %s = %s) AS verImg,
		       groupUniqArrayArray(%d)(ResourceAttributes.keys) AS resKeys,
		       groupUniqArrayArray(%d)(SpanAttributes.keys) AS spanKeys,
		       %s AS vcsRepos,
		       %s AS vcsRevs,
		       %s AS versions,
		       %s AS containers
		FROM otel_traces
		WHERE Timestamp >= ? AND Timestamp < ? AND %s
		GROUP BY ServiceName, ns, env, SpanKind
		ORDER BY spans DESC
		LIMIT %d`, sqlpart.ServiceNamespaceExpr(""), sqlpart.EnvExpr(""), apm.SQLStatusCodeError, sqlpart.SQLString(apm.EventNameException),
		ver, ver, ver, tag, apm.ConformanceKeysLimit, apm.ConformanceKeysLimit,
		values(apm.ResAttrVCSRepositoryURL), values(apm.ResAttrVCSRevision), values(apm.ResAttrServiceVersion), values(apm.ResAttrK8sContainer),
		service, conformanceKindRowLimit)
}

// conformanceLogQuery 每个服务的日志条数、带 TraceId 的、带异常的（带 SpanId、WARN 及以上、有 exception.* 属性的键）
func conformanceLogQuery(services int) string {
	hasException := "(has(LogAttributes.keys, " + sqlpart.SQLString(apm.AttrExceptionType) + ") OR has(LogAttributes.keys, " + sqlpart.SQLString(apm.AttrExceptionMessage) + "))"
	return fmt.Sprintf(`
		SELECT ServiceName, %s AS ns, %s AS env,
		       count() AS logs,
		       countIf(TraceId != '') AS withTrace,
		       countIf(SpanId != '' AND %s AND %s) AS withException
		FROM otel_logs
		WHERE Timestamp >= ? AND Timestamp < ? AND ServiceName IN (%s)
		GROUP BY ServiceName, ns, env
		LIMIT %d`, sqlpart.ServiceNamespaceExpr(""), sqlpart.EnvExpr(""), logquery.LogExceptionLevelCondition, hasException, sqlpart.Placeholders(services), conformanceLogRowLimit)
}

// conformanceMetricQuery 每个服务的指标名与它在哪张表（= 类型）；每个服务最多 ConformanceKeysLimit 个
func conformanceMetricQuery(services int) string {
	parts := make([]string, len(conformanceMetricTables))
	for i, t := range conformanceMetricTables {
		parts[i] = fmt.Sprintf(`
			SELECT ServiceName, %s AS ns, %s AS env, MetricName, %s AS typ
			FROM %s
			WHERE TimeUnix >= ? AND TimeUnix < ? AND ServiceName IN (%s)
			GROUP BY ServiceName, ns, env, MetricName`, sqlpart.ServiceNamespaceExpr(""), sqlpart.EnvExpr(""), sqlpart.SQLString(t.typ), t.table, sqlpart.Placeholders(services))
	}
	return fmt.Sprintf(`
		SELECT ServiceName, ns, env, MetricName, typ FROM (%s
		)
		ORDER BY ServiceName, ns, env, MetricName, typ
		LIMIT %d BY ServiceName, ns, env
		LIMIT %d`, strings.Join(parts, "\n\t\t\tUNION ALL"), apm.ConformanceKeysLimit, conformanceMetricRowLimit)
}
