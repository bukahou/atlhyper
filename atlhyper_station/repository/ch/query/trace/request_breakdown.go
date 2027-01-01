package trace

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

const (
	// breakdownTimeout 一次「请求从哪来」最多跑多久（三条查询合计；驱动按它给 ClickHouse 带上执行时间上限）
	breakdownTimeout = 20 * time.Second
	// callerLead 上一段比这一段早开始：找上一段时往前多看这么久
	callerLead = time.Minute
	// maxBreakdownCallers 最多列几个调用方
	maxBreakdownCallers = 10
)

// clientNameExpr User-Agent 的第一段（kube-probe/1.31、curl/8.5.0、Go-http-client/1.1）；浏览器的第一段都一样，按系统归类
func clientNameExpr() string {
	ua := sqlpart.SpanAttrExpr(apm.AttrUserAgent)
	return "if(" + ua + " LIKE 'Mozilla/%', concat('browser ', " + userAgentFamilyExpr(ua) + "), substringUTF8(splitByChar(' ', " + ua + ")[1], 1, 64))"
}

// breakdownFields 按哪几样分
func breakdownFields() []struct{ name, expr string } {
	return []struct{ name, expr string }{
		{apm.BreakdownOperation, "CAST(" + OperationExpr() + ", 'String')"}, // 各样要同一个类型才放得进一个数组
		{apm.BreakdownClient, clientNameExpr()},
		{apm.AttrClientAddress.Name, sqlpart.SpanAttrExpr(apm.AttrClientAddress)},
		{apm.AttrHTTPStatus.Name, httpStatusExpr()},
		{apm.ResAttrK8sPod.Name, sqlpart.ResourceAttrExpr("", apm.ResAttrK8sPod)},
	}
}

// breakdownValuesQuery 一次扫描按每一样的每个取值数请求；每一样只留次数最多的几个
func breakdownValuesQuery(where string) string {
	fields := breakdownFields()
	pairs := make([]string, len(fields))
	for i, f := range fields {
		pairs[i] = fmt.Sprintf("('%s', %s)", f.name, f.expr)
	}
	return fmt.Sprintf(`
		SELECT fv.1 AS field, fv.2 AS value,
		       %s AS requests,
		       %s AS errs,
		       quantile(0.95)(Duration) / 1e6 AS p95Ms,
		       max(Duration) / 1e6 AS maxMs
		FROM otel_traces
		ARRAY JOIN [%s] AS fv
		WHERE %s
		GROUP BY field, value
		ORDER BY requests DESC, value
		LIMIT %d BY field
		LIMIT %d
	`, sqlpart.EstimatedRows(), sqlpart.EstimatedRowsIf(ServerFailureCond()), strings.Join(pairs, ",\n\t\t    "), where, apm.BreakdownTopValues, apm.BreakdownTopValues*len(fields))
}

// breakdownCallersQuery 最近的 BreakdownCallerSample 个有上一段的请求，上一段是哪个服务。
// 上一段按这些请求的 TraceId 找（跳数索引跳得过别的数据），⛔ 不把整段时间的两份段表对在一起
func breakdownCallersQuery(where string, parentTime []string) string {
	recent := fmt.Sprintf(`FROM otel_traces WHERE %s AND ParentSpanId != '' ORDER BY Timestamp DESC LIMIT %d`, where, apm.BreakdownCallerSample)
	return fmt.Sprintf(`
		SELECT p.ns AS callerNs, p.name AS callerName, count() AS requests, countIf(c.failed) AS errs
		FROM (SELECT TraceId AS traceId, ParentSpanId AS parentId, (%s) AS failed %s) AS c
		LEFT JOIN (
		    SELECT TraceId AS traceId, SpanId AS spanId, ServiceName AS name, %s AS ns
		    FROM otel_traces
		    WHERE %s AND TraceId IN (SELECT TraceId %s)
		) AS p ON c.traceId = p.traceId AND c.parentId = p.spanId
		GROUP BY callerNs, callerName
		ORDER BY requests DESC, callerName
		LIMIT %d
	`, ServerFailureCond(), recent, sqlpart.ServiceNamespaceExpr(""), strings.Join(parentTime, " AND "), recent, maxBreakdownCallers)
}

// GetRequestBreakdown 见 repository.TraceQueryRepository
func (r *traceRepository) GetRequestBreakdown(ctx context.Context, q repository.RequestBreakdownQuery) (*apm.RequestBreakdown, error) {
	ctx, cancel := context.WithTimeout(ctx, breakdownTimeout)
	defer cancel()
	conds, args := TraceTimeCondition("Timestamp", q.Since, q.StartTime, q.EndTime)
	svcConds, svcArgs := serviceCond(q.Service, q.Scope)
	conds, args = append(conds, svcConds...), append(args, svcArgs...)
	if q.Operation != "" {
		conds, args = append(conds, OperationExpr()+" = ?"), append(args, q.Operation)
	}
	where := strings.Join(append(conds, "SpanKind = "+apm.SQLSpanKindServer), " AND ")
	out := &apm.RequestBreakdown{Fields: []apm.RequestBreakdownField{}, Callers: []apm.RequestCaller{}}
	skips := sqlpart.NewScanSkips("GetRequestBreakdown")
	defer skips.Report()

	each := func(query string, args []any, scan func(func(...any) error) error) error {
		rows, err := r.client.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows.Scan); err != nil {
				skips.Add(err)
			}
		}
		return rows.Err()
	}

	totals := fmt.Sprintf("SELECT %s AS requests, %s AS errs, %s AS noParent FROM otel_traces WHERE %s LIMIT 1",
		sqlpart.EstimatedRows(), sqlpart.EstimatedRowsIf(ServerFailureCond()), sqlpart.EstimatedRowsIf("ParentSpanId = ''"), where)
	if err := each(totals, args, func(scan func(...any) error) error { return scan(&out.Requests, &out.Errors, &out.NoParent) }); err != nil {
		return nil, fmt.Errorf("请求从哪来，总数: %w", err)
	}
	if out.Requests == 0 {
		return out, nil
	}

	at := map[string]int{}
	for i, f := range breakdownFields() {
		at[f.name] = i
		out.Fields = append(out.Fields, apm.RequestBreakdownField{Field: f.name, Values: []apm.RequestBreakdownValue{}})
	}
	if err := each(breakdownValuesQuery(where), args, func(scan func(...any) error) error {
		var field string
		var v apm.RequestBreakdownValue
		if err := scan(&field, &v.Value, &v.Requests, &v.Errors, &v.P95Ms, &v.MaxMs); err != nil {
			return err
		}
		v.P95Ms, v.MaxMs = sqlpart.RoundTo(v.P95Ms, 2), sqlpart.RoundTo(v.MaxMs, 2)
		if i, ok := at[field]; ok {
			out.Fields[i].Values = append(out.Fields[i].Values, v)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("请求从哪来，各取值: %w", err)
	}
	if out.NoParent == out.Requests {
		return out, nil // 没有一个带上一段：不用再找
	}

	parentTime, parentArgs := parentTimeCondition(q)
	callerArgs := append(append(append([]any{}, args...), parentArgs...), args...)
	if err := each(breakdownCallersQuery(where, parentTime), callerArgs, func(scan func(...any) error) error {
		var c apm.RequestCaller
		if err := scan(&c.Namespace, &c.Name, &c.Requests, &c.Errors); err != nil {
			return err
		}
		out.CallersOf += c.Requests
		out.Callers = append(out.Callers, c)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("请求从哪来，调用方: %w", err)
	}
	return out, nil
}

// parentTimeCondition 找上一段的时间范围：上一段开始得更早，起点往前多看 callerLead
func parentTimeCondition(q repository.RequestBreakdownQuery) ([]string, []any) {
	if start, err := time.Parse(time.RFC3339Nano, q.StartTime); err == nil && q.EndTime != "" {
		return TraceTimeCondition("Timestamp", q.Since, start.Add(-callerLead).Format(time.RFC3339Nano), q.EndTime)
	}
	return TraceTimeCondition("Timestamp", q.Since+callerLead, "", "")
}
