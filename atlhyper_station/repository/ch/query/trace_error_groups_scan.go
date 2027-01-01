// trace_error_groups_scan.go 错误合并各条查询的结果各读进结果的哪一部分。

package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

func (r *traceRepository) scanErrorGroups(ctx context.Context, e errorSQL, limit int) ([]apm.ErrorGroupStat, bool, error) {
	rows, err := r.client.Query(ctx, errorGroupsSQL(e), append(append([]any(nil), e.args...), limit+1)...)
	if err != nil {
		return nil, false, fmt.Errorf("error groups: %w", err)
	}
	defer rows.Close()
	skips := sqlpart.NewScanSkips("errorGroups")
	defer skips.Report()
	groups := []apm.ErrorGroupStat{}
	for rows.Next() {
		var g apm.ErrorGroupStat
		var n, traces, fromLogs uint64
		var status int32
		if err := rows.Scan(&g.Service, &g.Namespace, &g.Environment, &g.ErrorType, &g.Operation, &g.Peer, &g.Class, &n, &traces, &g.FirstAt, &g.LastAt, &status, &g.Method, &fromLogs); err != nil {
			skips.Add(err)
			continue
		}
		g.Count, g.Traces, g.Samples, g.StatusCode, g.TypeFromLogs = int64(n), int64(traces), []apm.ErrorSample{}, int(status), int64(fromLogs)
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
	skips := sqlpart.NewScanSkips("errorGroupSeries")
	defer skips.Report()
	for rows.Next() {
		var k apm.ErrorGroupKey
		var bucket time.Time
		var n uint64
		if err := rows.Scan(&k.Service, &k.Namespace, &k.Environment, &k.ErrorType, &k.Operation, &k.Peer, &k.Class, &bucket, &n); err != nil {
			skips.Add(err)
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
	skips := sqlpart.NewScanSkips("errorGroupSamples")
	defer skips.Report()
	for rows.Next() {
		var k apm.ErrorGroupKey
		var s apm.ErrorSample
		var duration int64
		var status, codeLine, spanCodeLine int32
		if err := rows.Scan(&k.Service, &k.Namespace, &k.Environment, &k.ErrorType, &k.Operation, &k.Peer, &k.Class, &s.TraceID, &s.SpanID, &s.Timestamp, &duration, &s.Pod, &s.Message, &s.Stacktrace, &status,
			&s.Source, &s.CodeFile, &codeLine, &s.CodeFunction, &s.SpanCodeFile, &spanCodeLine, &s.SpanCodeFunction, &s.Route, &s.Version); err != nil {
			skips.Add(err)
			continue
		}
		if i, ok := index[k]; ok {
			s.DurationMs, s.StatusCode, s.CodeLine, s.SpanCodeLine = sqlpart.RoundTo(parseDurationNanos(duration), 2), int(status), int(codeLine), int(spanCodeLine)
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
	skips := sqlpart.NewScanSkips("errorGroupBaseline")
	defer skips.Report()
	out := []apm.ErrorGroupBaseline{}
	for rows.Next() {
		var b apm.ErrorGroupBaseline
		var n uint64
		if err := rows.Scan(&b.Service, &b.Namespace, &b.Environment, &b.ErrorType, &b.Operation, &b.Peer, &b.Class, &n); err != nil {
			skips.Add(err)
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
	skips := sqlpart.NewScanSkips("errorServiceRequests")
	defer skips.Report()
	byName, byService := map[string]int64{}, []apm.ServiceRequestCount{}
	for rows.Next() {
		var c apm.ServiceRequestCount
		var n uint64
		if err := rows.Scan(&c.Service, &c.Namespace, &c.Environment, &n); err != nil {
			skips.Add(err)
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
	skips := sqlpart.NewScanSkips("errorGroupDimensions")
	defer skips.Report()
	out := []apm.ErrorDimension{}
	for rows.Next() {
		var d apm.ErrorDimension
		var n uint64
		if err := rows.Scan(&d.Field, &d.Value, &n); err != nil {
			skips.Add(err)
			continue
		}
		d.Count = int64(n)
		out = append(out, d)
	}
	return out, rows.Err()
}
