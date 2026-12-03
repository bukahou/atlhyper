package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
)

// trace_error_groups.go — 错误合并（S4）
//
// 同一种错误 = 服务 + 错误类型 + 出错的操作（span 名）。错误类型取 span 上第一个异常事件的 exception.type；
// 没有异常事件时为空串。⛔ 不按错误信息的文字归并（信息里有编号、地址）。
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
)

// 第一个异常事件上的属性（没有异常事件时下标为 0，ClickHouse 取到空 Map，属性为空串）
var (
	exceptionAttrs  = "Events.Attributes[indexOf(Events.Name, '" + apm.EventNameException + "')]"
	errorTypeExpr   = exceptionAttrs + "['" + apm.AttrExceptionType + "']"
	errorMsgExpr    = "if(" + exceptionAttrs + "['" + apm.AttrExceptionMessage + "'] != '', " + exceptionAttrs + "['" + apm.AttrExceptionMessage + "'], StatusMessage)"
	errorStackExpr  = exceptionAttrs + "['" + apm.AttrExceptionStacktrace + "']"
	errorGroupByCol = "ServiceName, err_type, SpanName"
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
	if q.Operation != "" {
		conds = append(conds, "SpanName = ?")
		args = append(args, q.Operation)
	}
	if q.Group {
		conds = append(conds, errorTypeExpr+" = ?")
		args = append(args, q.ErrorType)
	}
	return strings.Join(conds, " AND "), args
}

func errorGroupsSQL(where string) string {
	return `
		SELECT ServiceName, ` + errorTypeExpr + ` AS err_type, SpanName,
		       any(` + serviceNamespaceExpr("") + `) AS ns,
		       count() AS n, uniqExact(TraceId) AS traces,
		       min(Timestamp) AS first_at, max(Timestamp) AS last_at
		FROM otel_traces
		WHERE ` + where + `
		GROUP BY ` + errorGroupByCol + `
		ORDER BY n DESC
		LIMIT ?
	`
}

func errorSeriesSQL(where string, step int) string {
	return fmt.Sprintf(`
		SELECT ServiceName, %s AS err_type, SpanName,
		       toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket, count() AS n
		FROM otel_traces
		WHERE %s
		GROUP BY %s, bucket
		LIMIT %d
	`, errorTypeExpr, step, where, errorGroupByCol, errorSeriesRowLimit)
}

// errorSamplesSQL 每种取最近的几条，带堆栈的排前面
func errorSamplesSQL(where string, perGroup int) string {
	return fmt.Sprintf(`
		SELECT ServiceName, %s AS err_type, SpanName,
		       TraceId, SpanId, Timestamp, Duration,
		       ResourceAttributes['%s'] AS pod,
		       %s AS msg, %s AS stack
		FROM otel_traces
		WHERE %s
		ORDER BY (stack != '') DESC, Timestamp DESC
		LIMIT %d BY %s
		LIMIT %d
	`, errorTypeExpr, apm.ResAttrK8sPod, errorMsgExpr, errorStackExpr, where, perGroup, errorGroupByCol, errorSampleRowLimit)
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
	if q.Operation != "" {
		conds = append(conds, "SpanName = ?")
		args = append(args, q.Operation)
	}
	if q.Group {
		conds = append(conds, errorTypeExpr+" = ?")
		args = append(args, q.ErrorType)
	}
	return fmt.Sprintf(`
		SELECT ServiceName, %s AS err_type, SpanName, count() AS n
		FROM otel_traces
		WHERE %s
		GROUP BY %s
		LIMIT %d
	`, errorTypeExpr, strings.Join(conds, " AND "), errorGroupByCol, errorBaselineRowLimit), args
}

func errorRequestsSQL() string {
	return fmt.Sprintf(`
		SELECT ServiceName, count() AS n
		FROM otel_traces
		WHERE SpanKind = %s AND Timestamp >= ? AND Timestamp < ?
		GROUP BY ServiceName
		LIMIT %d
	`, apm.SQLSpanKindServer, errorRequestsRowLimit)
}

// errorDimensionsSQL 出错的 span 在 Pod / 版本 / 节点上的分布（只在查单个分组时用）
func errorDimensionsSQL(where string) string {
	return fmt.Sprintf(`
		SELECT f, v, count() AS n
		FROM (
			SELECT arrayJoin([('%s', ResourceAttributes['%s']), ('%s', ResourceAttributes['%s']), ('%s', ResourceAttributes['%s'])]) AS fv,
			       fv.1 AS f, fv.2 AS v
			FROM otel_traces
			WHERE %s
		)
		WHERE v != ''
		GROUP BY f, v
		ORDER BY n DESC
		LIMIT %d BY f
		LIMIT %d
	`, apm.ErrorDimPod, apm.ResAttrK8sPod, apm.ErrorDimVersion, apm.ResAttrServiceVer, apm.ErrorDimNode, apm.ResAttrK8sNode,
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
		ServiceRequests: map[string]int64{}, Dimensions: []apm.ErrorDimension{},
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
	if q.BaselineDays > 0 {
		out.BaselineDays = q.BaselineDays
		bq, bargs := errorBaselineSQL(q, from, to, q.BaselineDays)
		if out.Baseline, err = r.scanErrorBaseline(ctx, bq, bargs, index); err != nil {
			return nil, err
		}
	}
	if out.ServiceRequests, err = r.scanServiceRequests(ctx, from, to); err != nil {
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
		if err := rows.Scan(&g.Service, &g.ErrorType, &g.Operation, &g.Namespace, &n, &traces, &g.FirstAt, &g.LastAt); err != nil {
			skips.add(err)
			continue
		}
		g.Count, g.Traces, g.Samples = int64(n), int64(traces), []apm.ErrorSample{}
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
		if err := rows.Scan(&k.Service, &k.ErrorType, &k.Operation, &bucket, &n); err != nil {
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
		if err := rows.Scan(&k.Service, &k.ErrorType, &k.Operation, &s.TraceID, &s.SpanID, &s.Timestamp, &duration, &s.Pod, &s.Message, &s.Stacktrace); err != nil {
			skips.add(err)
			continue
		}
		if i, ok := index[k]; ok {
			s.DurationMs = roundTo(parseDurationNanos(duration), 2)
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
		if err := rows.Scan(&b.Service, &b.ErrorType, &b.Operation, &n); err != nil {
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

func (r *traceRepository) scanServiceRequests(ctx context.Context, from, to time.Time) (map[string]int64, error) {
	rows, err := r.client.Query(ctx, errorRequestsSQL(), from, to)
	if err != nil {
		return nil, fmt.Errorf("service requests: %w", err)
	}
	defer rows.Close()
	skips := newScanSkips("errorServiceRequests")
	defer skips.report()
	out := map[string]int64{}
	for rows.Next() {
		var svc string
		var n uint64
		if err := rows.Scan(&svc, &n); err != nil {
			skips.add(err)
			continue
		}
		out[svc] = int64(n)
	}
	return out, rows.Err()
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
