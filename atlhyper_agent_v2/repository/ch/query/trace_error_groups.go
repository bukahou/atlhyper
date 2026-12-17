package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
)

// trace_error_groups.go — 错误合并（S4）
//
// 同一种错误 = 服务（服务名、命名空间、环境）+ 错误类型 + 出错的操作 + 调的是谁。错误类型取 span 上第一个异常事件的 exception.type，
// 没有异常事件时为空串；操作与对端按 apm.OperationOf / apm.PeerOf 的规则（operation.go 的 SQL 写法）：
// 调用别人的段不再都叫 HTTP POST，路径里的编号折叠。⛔ 不按错误信息的文字归并（信息里有编号、地址）。
//
// dev / prod 共用 ClickHouse：每条查询都带时间范围（[From, To)）与 LIMIT，只看 StatusCode = Error 的 span。

// 各查询的行数上限
const (
	errorGroupsMaxLimit     = 500   // 最多几种
	errorSeriesRowLimit     = 50000 // 分桶次数：种数 × 桶数
	errorSampleRowLimit     = 5000  // 样例：种数 × 每种条数
	errorBaselineRowLimit   = 5000  // 过去同一时段
	errorRequestsRowLimit   = 1000  // 各服务的入口请求数
	errorDimensionsPerField = 5     // 每个维度取前几个值
	errorDimensionsRowLimit = 50
	// sampleRootMargin 认样例请求的根时，时间范围前后各放宽多少（根那一段比出错的那一段早开始、晚结束）
	sampleRootMargin = 10 * time.Minute
)

// 第一个异常事件上的属性（没有异常事件时下标为 0，ClickHouse 取到空 Map，属性为空串）
var (
	exceptionAttrs = "Events.Attributes[indexOf(Events.Name, '" + apm.EventNameException + "')]"
	errorTypeExpr  = exceptionAttrs + "['" + apm.AttrExceptionType + "']"
	errorMsgExpr   = "if(" + exceptionAttrs + "['" + apm.AttrExceptionMessage + "'] != '', " + exceptionAttrs + "['" + apm.AttrExceptionMessage + "'], StatusMessage)"
	errorStackExpr = exceptionAttrs + "['" + apm.AttrExceptionStacktrace + "']"
	// errorKeyCols 分组键的七列（与 apm.ErrorGroupKey 同序）：命名空间与环境按服务清单同一个取法；
	// 类别也是「同一种」的一部分（同一个操作的 404 与 500 是两种错误）
	errorKeyCols = "ServiceName, " + serviceNamespaceExpr("") + " AS ns, " + envExpr("") + " AS env, " +
		errorTypeExpr + " AS err_type, " + operationExpr() + " AS op, " + peerExpr() + " AS peer, " + errorClassExpr() + " AS cls"
	errorGroupByCol = "ServiceName, ns, env, err_type, op, peer, cls"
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

// errorGroupsWhere 共同的条件：出错的 span、时间范围、可选的服务 / 操作 / 类型
func errorGroupsWhere(q repository.ErrorGroupsQuery, from, to time.Time) (string, []any) {
	conds := []string{"StatusCode = " + apm.SQLStatusCodeError, "Timestamp >= ?", "Timestamp < ?"}
	args := []any{from, to}
	if q.Service != "" {
		conds = append(conds, "ServiceName = ?")
		args = append(args, q.Service)
	}
	conds, args = errorKeyConds(q, conds, args)
	return strings.Join(conds, " AND "), args
}

// errorKeyConds 按命名空间、环境、操作筛；Group 时再按类型与对端精确到一种（对端可以是空串）
func errorKeyConds(q repository.ErrorGroupsQuery, conds []string, args []any) ([]string, []any) {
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
		conds = append(conds, errorTypeExpr+" = ?", peerExpr()+" = ?", errorClassExpr()+" = ?")
		args = append(args, q.ErrorType, q.Peer, q.Class)
	}
	return conds, args
}

func errorGroupsSQL(where string) string {
	return `
		SELECT ` + errorKeyCols + `,
		       count() AS n, uniqExact(TraceId) AS traces,
		       min(Timestamp) AS first_at, max(Timestamp) AS last_at,
		       toInt32OrZero(topKIf(1)(` + httpStatusExpr() + `, ` + httpStatusExpr() + ` != '')[1]) AS status,
		       anyIf(` + spanAttrExpr(apm.AttrHTTPMethod) + `, ` + spanAttrExpr(apm.AttrHTTPMethod) + ` != '') AS method
		FROM otel_traces
		WHERE ` + where + `
		GROUP BY ` + errorGroupByCol + `
		ORDER BY n DESC
		LIMIT ?
	`
}

func errorSeriesSQL(where string, step int) string {
	return fmt.Sprintf(`
		SELECT %s,
		       toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket, count() AS n
		FROM otel_traces
		WHERE %s
		GROUP BY %s, bucket
		LIMIT %d
	`, errorKeyCols, step, where, errorGroupByCol, errorSeriesRowLimit)
}

// errorSamplesSQL 每种取最近的几条，带堆栈的排前面
func errorSamplesSQL(where string, perGroup int) string {
	return fmt.Sprintf(`
		SELECT %s,
		       TraceId, SpanId, Timestamp, Duration,
		       %s AS pod,
		       %s AS msg, %s AS stack, toInt32OrZero(%s) AS status
		FROM otel_traces
		WHERE %s
		ORDER BY (stack != '') DESC, Timestamp DESC
		LIMIT %d BY %s
		LIMIT %d
	`, errorKeyCols, resourceAttrExpr("", apm.ResAttrK8sPod), errorMsgExpr, errorStackExpr, httpStatusExpr(), where, perGroup, errorGroupByCol, errorSampleRowLimit)
}

// errorBaselineSQL 过去 days 天的同一时段（每天一段 [from-d天, to-d天)）
func errorBaselineSQL(q repository.ErrorGroupsQuery, from, to time.Time, days int) (string, []any) {
	ranges := make([]string, 0, days)
	args := make([]any, 0, days*2+3)
	for d := 1; d <= days; d++ {
		shift := time.Duration(d) * 24 * time.Hour
		ranges = append(ranges, "(Timestamp >= ? AND Timestamp < ?)")
		args = append(args, from.Add(-shift), to.Add(-shift))
	}
	conds := []string{"StatusCode = " + apm.SQLStatusCodeError, "(" + strings.Join(ranges, " OR ") + ")"}
	if q.Service != "" {
		conds = append(conds, "ServiceName = ?")
		args = append(args, q.Service)
	}
	conds, args = errorKeyConds(q, conds, args)
	return fmt.Sprintf(`
		SELECT %s, count() AS n
		FROM otel_traces
		WHERE %s
		GROUP BY %s
		LIMIT %d
	`, errorKeyCols, strings.Join(conds, " AND "), errorGroupByCol, errorBaselineRowLimit), args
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

// errorDimensionsSQL 出错的 span 在 Pod / 版本 / 节点上的分布（只在查单个分组时用）
func errorDimensionsSQL(where string) string {
	return fmt.Sprintf(`
		SELECT f, v, count() AS n
		FROM (
			SELECT arrayJoin([('%s', %s), ('%s', %s), ('%s', %s)]) AS fv,
			       fv.1 AS f, fv.2 AS v
			FROM otel_traces
			WHERE %s
		)
		WHERE v != ''
		GROUP BY f, v
		ORDER BY n DESC
		LIMIT %d BY f
		LIMIT %d
	`, apm.ErrorDimPod, resourceAttrExpr("", apm.ResAttrK8sPod), apm.ErrorDimVersion, resourceAttrExpr("", apm.ResAttrServiceVersion),
		apm.ErrorDimNode, resourceAttrExpr("", apm.ResAttrK8sNode),
		where, errorDimensionsPerField, errorDimensionsRowLimit)
}

// GetErrorGroups 分组计数，按需再取分桶次数、样例、过去同一时段、各服务的请求数、分布
func (r *traceRepository) GetErrorGroups(ctx context.Context, q repository.ErrorGroupsQuery) (*apm.ErrorGroupsResult, error) {
	if !q.From.Before(q.To) {
		return nil, fmt.Errorf("error groups: from 要早于 to")
	}
	step := errorGroupStep(q.To.Sub(q.From))
	if q.StepSeconds > 0 {
		step = q.StepSeconds
	}
	from := q.From.UTC().Truncate(time.Duration(step) * time.Second)
	to := q.To.UTC()
	limit := q.Limit
	if limit <= 0 || limit > errorGroupsMaxLimit {
		limit = errorGroupsMaxLimit
	}
	samples := q.Samples
	if samples <= 0 {
		samples = 1
	}
	out := &apm.ErrorGroupsResult{
		From: from, To: to, StepSeconds: step,
		Groups: []apm.ErrorGroupStat{}, Baseline: []apm.ErrorGroupBaseline{},
		ServiceRequests: map[string]int64{}, ServiceEnvRequests: []apm.ServiceRequestCount{}, Dimensions: []apm.ErrorDimension{},
		Scheme: apm.ErrorGroupScheme,
	}
	where, args := errorGroupsWhere(q, from, to)

	groups, truncated, err := r.scanErrorGroups(ctx, where, args, limit)
	if err != nil {
		return nil, err
	}
	out.Groups, out.Truncated = groups, truncated
	if len(groups) == 0 {
		return out, nil
	}
	index := make(map[apm.ErrorGroupKey]int, len(groups))
	for i := range out.Groups {
		index[out.Groups[i].ErrorGroupKey] = i
	}

	if q.Series {
		n := int((to.Sub(from) + time.Duration(step)*time.Second - 1) / (time.Duration(step) * time.Second))
		for i := range out.Groups {
			out.Groups[i].Buckets = make([]int64, n)
		}
		if err := r.scanErrorSeries(ctx, errorSeriesSQL(where, step), args, from, step, index, out.Groups); err != nil {
			return nil, err
		}
	}
	if err := r.scanErrorSamples(ctx, errorSamplesSQL(where, samples), args, index, out.Groups); err != nil {
		return nil, err
	}
	if q.Group {
		r.attachSampleRoots(ctx, out.Groups, from, to)
	}
	if q.BaselineDays > 0 {
		out.BaselineDays = q.BaselineDays
		bq, bargs := errorBaselineSQL(q, from, to, q.BaselineDays)
		if out.Baseline, err = r.scanErrorBaseline(ctx, bq, bargs, index); err != nil {
			return nil, err
		}
	}
	if out.ServiceRequests, out.ServiceEnvRequests, err = r.scanServiceRequests(ctx, from, to); err != nil {
		return nil, err
	}
	if q.Group {
		if out.Dimensions, err = r.scanErrorDimensions(ctx, errorDimensionsSQL(where), args); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *traceRepository) scanErrorGroups(ctx context.Context, where string, args []any, limit int) ([]apm.ErrorGroupStat, bool, error) {
	rows, err := r.client.Query(ctx, errorGroupsSQL(where), append(args, limit+1)...)
	if err != nil {
		return nil, false, fmt.Errorf("error groups: %w", err)
	}
	defer rows.Close()
	skips := newScanSkips("errorGroups")
	defer skips.report()
	groups := []apm.ErrorGroupStat{}
	for rows.Next() {
		var g apm.ErrorGroupStat
		var n, traces uint64
		var status int32
		if err := rows.Scan(&g.Service, &g.Namespace, &g.Environment, &g.ErrorType, &g.Operation, &g.Peer, &g.Class, &n, &traces, &g.FirstAt, &g.LastAt, &status, &g.Method); err != nil {
			skips.add(err)
			continue
		}
		g.Count, g.Traces, g.Samples, g.StatusCode = int64(n), int64(traces), []apm.ErrorSample{}, int(status)
		groups = append(groups, g)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("error groups: %w", err)
	}
	if len(groups) > limit {
		return groups[:limit], true, nil
	}
	return groups, false, nil
}

func (r *traceRepository) scanErrorSeries(ctx context.Context, query string, args []any, from time.Time, step int, index map[apm.ErrorGroupKey]int, groups []apm.ErrorGroupStat) error {
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("error group series: %w", err)
	}
	defer rows.Close()
	skips := newScanSkips("errorGroupSeries")
	defer skips.report()
	for rows.Next() {
		var k apm.ErrorGroupKey
		var bucket time.Time
		var n uint64
		if err := rows.Scan(&k.Service, &k.Namespace, &k.Environment, &k.ErrorType, &k.Operation, &k.Peer, &k.Class, &bucket, &n); err != nil {
			skips.add(err)
			continue
		}
		i, ok := index[k]
		if !ok {
			continue // 不在前 limit 种里
		}
		b := int(bucket.UTC().Sub(from) / (time.Duration(step) * time.Second))
		if b >= 0 && b < len(groups[i].Buckets) {
			groups[i].Buckets[b] += int64(n)
		}
	}
	return rows.Err()
}

func (r *traceRepository) scanErrorSamples(ctx context.Context, query string, args []any, index map[apm.ErrorGroupKey]int, groups []apm.ErrorGroupStat) error {
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("error group samples: %w", err)
	}
	defer rows.Close()
	skips := newScanSkips("errorGroupSamples")
	defer skips.report()
	for rows.Next() {
		var k apm.ErrorGroupKey
		var s apm.ErrorSample
		var duration int64
		var status int32
		if err := rows.Scan(&k.Service, &k.Namespace, &k.Environment, &k.ErrorType, &k.Operation, &k.Peer, &k.Class, &s.TraceID, &s.SpanID, &s.Timestamp, &duration, &s.Pod, &s.Message, &s.Stacktrace, &status); err != nil {
			skips.add(err)
			continue
		}
		if i, ok := index[k]; ok {
			s.DurationMs, s.StatusCode = roundTo(parseDurationNanos(duration), 2), int(status)
			groups[i].Samples = append(groups[i].Samples, s)
		}
	}
	return rows.Err()
}

func (r *traceRepository) scanErrorBaseline(ctx context.Context, query string, args []any, index map[apm.ErrorGroupKey]int) ([]apm.ErrorGroupBaseline, error) {
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("error group baseline: %w", err)
	}
	defer rows.Close()
	skips := newScanSkips("errorGroupBaseline")
	defer skips.report()
	out := []apm.ErrorGroupBaseline{}
	for rows.Next() {
		var b apm.ErrorGroupBaseline
		var n uint64
		if err := rows.Scan(&b.Service, &b.Namespace, &b.Environment, &b.ErrorType, &b.Operation, &b.Peer, &b.Class, &n); err != nil {
			skips.add(err)
			continue
		}
		if _, ok := index[b.ErrorGroupKey]; ok {
			b.Count = int64(n)
			out = append(out, b)
		}
	}
	return out, rows.Err()
}

// scanServiceRequests 按服务名的合计（旧版主控用）与按（命名空间，服务名，环境）分开的
func (r *traceRepository) scanServiceRequests(ctx context.Context, from, to time.Time) (map[string]int64, []apm.ServiceRequestCount, error) {
	rows, err := r.client.Query(ctx, errorRequestsSQL(), from, to)
	if err != nil {
		return nil, nil, fmt.Errorf("service requests: %w", err)
	}
	defer rows.Close()
	skips := newScanSkips("errorServiceRequests")
	defer skips.report()
	byName, byService := map[string]int64{}, []apm.ServiceRequestCount{}
	for rows.Next() {
		var c apm.ServiceRequestCount
		var n uint64
		if err := rows.Scan(&c.Service, &c.Namespace, &c.Environment, &n); err != nil {
			skips.add(err)
			continue
		}
		c.Count = int64(n)
		byName[c.Service] += c.Count
		byService = append(byService, c)
	}
	return byName, byService, rows.Err()
}

func (r *traceRepository) scanErrorDimensions(ctx context.Context, query string, args []any) ([]apm.ErrorDimension, error) {
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("error group dimensions: %w", err)
	}
	defer rows.Close()
	skips := newScanSkips("errorGroupDimensions")
	defer skips.report()
	out := []apm.ErrorDimension{}
	for rows.Next() {
		var d apm.ErrorDimension
		var n uint64
		if err := rows.Scan(&d.Field, &d.Value, &n); err != nil {
			skips.add(err)
			continue
		}
		d.Count = int64(n)
		out = append(out, d)
	}
	return out, rows.Err()
}

// sampleRootsSQL 样例请求的根（与链路列表同一个认法，见 rootCandidateCols）：按 TraceId 精确查，带放宽的时间范围与 LIMIT
func sampleRootsSQL(n int) string {
	return fmt.Sprintf(`
		SELECT TraceId, %s
		FROM otel_traces
		WHERE TraceId IN (%s) AND Timestamp >= ? AND Timestamp < ?
		GROUP BY TraceId
		LIMIT %d
	`, rootCandidateCols(), placeholders(n), n)
}

// attachSampleRoots 给样例写上根请求（只在查单个分组时，样例只有几条）；查不到只是少这一项，不让详情失败
func (r *traceRepository) attachSampleRoots(ctx context.Context, groups []apm.ErrorGroupStat, from, to time.Time) {
	var ids []any
	seen := map[string]bool{}
	for _, g := range groups {
		for _, sm := range g.Samples {
			if !seen[sm.TraceID] {
				seen[sm.TraceID] = true
				ids = append(ids, sm.TraceID)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	rows, err := r.client.Query(ctx, sampleRootsSQL(len(ids)), append(ids, from.Add(-sampleRootMargin), to.Add(sampleRootMargin))...)
	if err != nil {
		logger.Warn("查样例请求的根失败，样例不写根请求", "err", err)
		return
	}
	defer rows.Close()
	skips := newScanSkips("errorSampleRoots")
	defer skips.report()
	type root struct{ service, operation string }
	roots := map[string]root{}
	for rows.Next() {
		var traceID string
		var rc rootColumns
		if err := rows.Scan(append([]any{&traceID}, rc.dest()...)...); err != nil {
			skips.add(err)
			continue
		}
		svc, op := rc.root()
		roots[traceID] = root{svc, op}
	}
	for gi := range groups {
		for si := range groups[gi].Samples {
			sm := &groups[gi].Samples[si]
			if rt, ok := roots[sm.TraceID]; ok {
				sm.RootService, sm.RootOperation = rt.service, rt.operation
			}
		}
	}
}
