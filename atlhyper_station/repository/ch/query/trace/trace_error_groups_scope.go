// trace_error_groups_scope.go 错误合并各条查询共用的一层：键怎么算、异常从日志补、时间与筛选范围。

package trace

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository"
	logquery "AtlHyper/atlhyper_station/repository/ch/query/log"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// 第一个异常事件上的属性（没有异常事件时下标为 0，ClickHouse 取到空 Map，属性为空串）
var (
	exceptionAttrs  = "Events.Attributes[indexOf(Events.Name, '" + apm.EventNameException + "')]"
	hasEventExpr    = "has(Events.Name, '" + apm.EventNameException + "')"
	eventTypeExpr   = exceptionAttrs + "['" + apm.AttrExceptionType + "']"
	eventMsgExpr    = exceptionAttrs + "['" + apm.AttrExceptionMessage + "']"
	eventStackExpr  = exceptionAttrs + "['" + apm.AttrExceptionStacktrace + "']"
	errorGroupByCol = "ServiceName, ns, env, err_type, op, peer, cls"
)

// errorKeyCols 分组键的七列（与 apm.ErrorGroupKey 同序）：命名空间与环境按服务清单同一个取法；错误类型按 typeExpr；
// 类别也是「同一种」的一部分（同一个操作的 404 与 500 是两种错误）
func errorKeyCols(typeExpr string) string {
	return "ServiceName, " + sqlpart.ServiceNamespaceExpr("") + " AS ns, " + sqlpart.EnvExpr("") + " AS env, " +
		typeExpr + " AS err_type, " + OperationExpr() + " AS op, " + peerExpr() + " AS peer, " + errorClassExpr() + " AS cls"
}

// 同一段日志里的异常（errorLogsSubquery 的列；没对上的段为空串。ifNull：join_use_nulls 打开时没对上的是 NULL）
var (
	logTypeCol  = "ifNull(l_type, '')"
	logMsgCol   = "ifNull(l_msg, '')"
	logStackCol = "ifNull(l_stack, '')"
	logFileCol  = "ifNull(l_file, '')"
	logLineCol  = "ifNull(l_line, '')"
	logFuncCol  = "ifNull(l_func, '')"
	hasLogExpr  = "(" + logTypeCol + " != '' OR " + logMsgCol + " != '')"
	// errorTypeExpr 错误类型：span 事件的；没有时取同一段日志记录里的
	errorTypeExpr = "if(" + eventTypeExpr + " != '', " + eventTypeExpr + ", " + logTypeCol + ")"
	// typeFromLogsExpr 错误类型来自同一段日志记录的段（span 事件没有类型）：这些段在第 4 版的分法里归在异常类型为空的那一种
	typeFromLogsExpr = "countIf(" + eventTypeExpr + " = '' AND " + logTypeCol + " != '')"
	// 样例的消息、堆栈、来源：有异常事件的照旧（消息没有时取状态信息）；没有时取同一段日志的；都没有时只有状态
	errorMsgExpr = "multiIf(" + eventMsgExpr + " != '', " + eventMsgExpr + ", " + hasEventExpr + ", StatusMessage, " +
		logMsgCol + " != '', " + logMsgCol + ", StatusMessage)"
	errorStackExpr  = "if(" + hasEventExpr + ", " + eventStackExpr + ", " + logStackCol + ")"
	errorSourceExpr = "multiIf(" + hasEventExpr + ", '" + apm.ErrorSourceSpanEvent + "', " + hasLogExpr + ", '" +
		apm.ErrorSourceLogRecord + "', '" + apm.ErrorSourceStatusMessage + "')"
)

// TimeRange 一段 [from, to)
type TimeRange struct{ From, To time.Time }

// SpanRangesCond 段的时间条件：一段时 Timestamp >= ? AND Timestamp < ?；几段时用 OR 连起来
func SpanRangesCond(ranges []TimeRange, pad time.Duration) (string, []any) {
	parts := make([]string, len(ranges))
	args := make([]any, 0, 2*len(ranges))
	for i, r := range ranges {
		parts[i] = "Timestamp >= ? AND Timestamp < ?"
		args = append(args, r.From, r.To.Add(pad))
	}
	if len(parts) == 1 {
		return parts[0], args
	}
	return "((" + strings.Join(parts, ") OR (") + "))", args
}

// errorLogsSubquery 同一段日志里的异常：同一时间范围（往后多放 errorLogsLag）里带 SpanId、带异常属性、WARN 及以上的日志，
// 按 TraceId, SpanId 取最早的一条；查一个服务时只取这个服务的，已知只看哪几个服务时（分组之后的几条查询）只取它们的
func errorLogsSubquery(service string, services []string, ranges []TimeRange) (string, []any) {
	cond, args := SpanRangesCond(ranges, errorLogsLag)
	conds := []string{cond, "SpanId != ''", logquery.LogExceptionLevelCondition, logExceptionCondition}
	switch {
	case service != "":
		conds = append(conds, "ServiceName = ?")
		args = append(args, service)
	case len(services) > 0:
		conds = append(conds, "ServiceName IN ("+sqlpart.Placeholders(len(services))+")")
		for _, svc := range services {
			args = append(args, svc)
		}
	}
	first := func(expr, alias string) string { return "argMin(" + expr + ", Timestamp) AS " + alias }
	return `(
			SELECT TraceId, SpanId, ` + strings.Join([]string{
		first("LogAttributes["+sqlpart.SQLString(apm.AttrExceptionType)+"]", "l_type"),
		first("LogAttributes["+sqlpart.SQLString(apm.AttrExceptionMessage)+"]", "l_msg"),
		first("LogAttributes["+sqlpart.SQLString(apm.AttrExceptionStacktrace)+"]", "l_stack"),
		first(sqlpart.LogAttrExpr(apm.AttrCodeFilePath), "l_file"),
		first(sqlpart.LogAttrExpr(apm.AttrCodeLineNumber), "l_line"),
		first(codeFunctionExpr("LogAttributes"), "l_func"),
	}, ", ") + `
			FROM otel_logs
			WHERE ` + strings.Join(conds, " AND ") + `
			GROUP BY TraceId, SpanId
			LIMIT ` + fmt.Sprint(errorLogsRowLimit) + `
		)`, args
}

// errorScope 一次查询看的出错的段：时间范围与筛选。services 不为空时日志子查询只取这几个服务的
// （分组之后的分桶、样例、同一时段、分布只要已分出的几种，它们的服务已知；同一段的日志与段是同一个服务）
type errorScope struct {
	q        repository.ErrorGroupsQuery
	ranges   []TimeRange
	services []string
}

func newErrorScope(q repository.ErrorGroupsQuery, ranges ...TimeRange) errorScope {
	return errorScope{q: q, ranges: ranges}
}

// typeExpr 错误类型的取法：EventTypesOnly 时只认 span 事件（第 4 版）
func (sc errorScope) typeExpr() string {
	if sc.q.EventTypesOnly {
		return eventTypeExpr
	}
	return errorTypeExpr
}

// errorSQL 一条错误查询的 FROM、WHERE、错误类型的取法与参数（FROM 的在前）
type errorSQL struct {
	from, where, typeExpr string
	args                  []any
}

// build 出错的段 LEFT JOIN 同一段日志里的异常（分组键的错误类型、样例的消息与堆栈都要）
func (sc errorScope) build() errorSQL {
	from, where, args := sc.sql(true)
	return errorSQL{from: from, where: where, typeExpr: sc.typeExpr(), args: args}
}

// source FROM 子句与它的参数：withLogs 时出错的段 LEFT JOIN 同一段日志里的异常
func (sc errorScope) source(withLogs bool) (string, []any) {
	if !withLogs {
		return "otel_traces", nil
	}
	sub, args := errorLogsSubquery(sc.q.Service, sc.services, sc.ranges)
	return "otel_traces LEFT JOIN " + sub + " AS l USING (TraceId, SpanId)", args
}

// where 共同的条件：出错的 span、时间范围、可选的服务 / 命名空间 / 环境 / 操作 / 类型
func (sc errorScope) where() (string, []any) {
	timeCond, args := SpanRangesCond(sc.ranges, 0)
	conds := []string{"StatusCode = " + apm.SQLStatusCodeError, timeCond}
	if sc.q.Service != "" {
		conds = append(conds, "ServiceName = ?")
		args = append(args, sc.q.Service)
	}
	conds, args = errorKeyConds(sc.q, sc.typeExpr(), conds, args)
	return strings.Join(conds, " AND "), args
}

// sql FROM 与 WHERE 一起：参数 FROM 的在前
func (sc errorScope) sql(withLogs bool) (from, where string, args []any) {
	from, fromArgs := sc.source(withLogs)
	where, whereArgs := sc.where()
	return from, where, append(fromArgs, whereArgs...)
}

// codeFunctionExpr 一处属性（SpanAttributes / LogAttributes）里的函数全限定名：现行名 code.function.name；
// 旧约定 code.function 只有函数名，有 code.namespace 时拼成「命名空间.函数」
func codeFunctionExpr(column string) string {
	col := func(n string) string { return column + "[" + sqlpart.SQLString(n) + "]" }
	cur, fn, ns := col(apm.AttrCodeFunctionName.Name), col(apm.AttrCodeFunctionName.Legacy[0]), col(apm.CodeNamespaceLegacy)
	return "if(" + cur + " != '', " + cur + ", if(" + ns + " != '' AND " + fn + " != '', concat(" + ns + ", '.', " + fn + "), " + fn + "))"
}
