package query

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/model/log"
)

// logRepository Log 查询仓库
type logRepository struct {
	client sdk.ClickHouseClient
}

// NewLogQueryRepository 创建 Log 查询仓库
func NewLogQueryRepository(client sdk.ClickHouseClient) repository.LogQueryRepository {
	return &logRepository{client: client}
}

// QueryLogs 查询日志（主查询 + 总数 + Facets；只要应用日志时另数没给的容器日志）
func (r *logRepository) QueryLogs(ctx context.Context, opts repository.LogQueryOptions) (*log.QueryResult, error) {
	if opts.Limit <= 0 {
		opts.Limit = 50
	}
	if opts.Limit > 500 {
		opts.Limit = 500
	}

	since := sqlpart.SinceSeconds(opts.Since)

	// 构建 WHERE 条件
	where, args, err := r.buildWhere(since, opts)
	if err != nil {
		return nil, err
	}

	// 并行执行 4 类查询
	type logsResult struct {
		entries []log.Entry
		err     error
	}
	type countResult struct {
		total int64
		err   error
	}
	type facetsResult struct {
		facets log.Facets
		err    error
	}

	logsCh := make(chan logsResult, 1)
	countCh := make(chan countResult, 1)
	facetsCh := make(chan facetsResult, 1)
	type withheldResult struct {
		n   *int64
		err error
	}
	withheldCh := make(chan withheldResult, 1)

	// 主查询
	go func() {
		entries, err := r.queryEntries(ctx, where, args, opts.Limit, opts.Offset)
		logsCh <- logsResult{entries, err}
	}()

	// 总数
	go func() {
		total, err := r.queryCount(ctx, where, args)
		countCh <- countResult{total, err}
	}()

	// Facets（仅基于时间范围，不受搜索条件限制）
	go func() {
		facets, err := r.queryFacets(ctx, since)
		facetsCh <- facetsResult{facets, err}
	}()

	// 只要应用日志时，没给的容器日志有几条
	go func() {
		n, err := r.countWithheldContainerLogs(ctx, since, opts)
		withheldCh <- withheldResult{n, err}
	}()

	lr := <-logsCh
	cr := <-countCh
	fr := <-facetsCh
	wr := <-withheldCh

	if lr.err != nil {
		return nil, fmt.Errorf("query logs: %w", lr.err)
	}
	if cr.err != nil {
		return nil, fmt.Errorf("query count: %w", cr.err)
	}
	if wr.err != nil {
		return nil, wr.err
	}

	result := &log.QueryResult{
		Logs:          lr.entries,
		Total:         cr.total,
		ContainerLogs: wr.n,
	}
	if fr.err == nil {
		result.Facets = fr.facets
	} else { // 分布只是附带的：正文照给，说明这一块没查到
		result.FacetsFailed = true
		logger.Warn("日志的分布没查到", "err", fr.err)
	}

	return result, nil
}

// queryEntries 查询日志条目
func (r *logRepository) queryEntries(ctx context.Context, where string, args []any, limit, offset int) ([]log.Entry, error) {
	query := fmt.Sprintf(`
		SELECT Timestamp, TraceId, SpanId, SeverityText, SeverityNumber,
		       ServiceName, Body, ScopeName,
		       LogAttributes, ResourceAttributes
		FROM otel_logs
		%s
		ORDER BY Timestamp DESC
		LIMIT %d OFFSET %d
	`, where, limit, offset)

	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []log.Entry
	for rows.Next() {
		var e log.Entry
		var attrs, resource map[string]string
		if err := rows.Scan(
			&e.Timestamp, &e.TraceId, &e.SpanId,
			&e.Severity, &e.SeverityNum,
			&e.ServiceName, &e.Body, &e.ScopeName,
			&attrs, &resource,
		); err != nil {
			return nil, fmt.Errorf("scan log entry: %w", err)
		}
		e.Attributes = attrs
		e.Resource = resource
		e.Level = log.LevelOf(e.Severity)
		entries = append(entries, e)
	}
	if entries == nil {
		entries = []log.Entry{}
	}
	return entries, rows.Err()
}

// queryCount 查询总数
func (r *logRepository) queryCount(ctx context.Context, where string, args []any) (int64, error) {
	query := fmt.Sprintf("SELECT count() FROM otel_logs %s", where)
	var total int64
	err := r.client.QueryRow(ctx, query, args...).Scan(&total)
	if err != nil {
		return 0, err
	}
	return total, nil
}

// queryFacets 查询分面统计（仅基于时间范围）
func (r *logRepository) queryFacets(ctx context.Context, since int64) (log.Facets, error) {
	timeWhere := fmt.Sprintf("WHERE Timestamp >= now() - INTERVAL %d SECOND", since)

	var facets log.Facets

	// Services
	services, err := r.queryFacet(ctx, "ServiceName", timeWhere)
	if err != nil {
		return facets, err
	}
	facets.Services = services

	// Severities
	severities, err := r.queryFacet(ctx, "SeverityText", timeWhere)
	if err != nil {
		return facets, err
	}
	facets.Severities = severities

	// Scopes
	scopes, err := r.queryFacet(ctx, "ScopeName", timeWhere)
	if err != nil {
		return facets, err
	}
	facets.Scopes = scopes

	return facets, nil
}

// queryFacet 查询单个分面
func (r *logRepository) queryFacet(ctx context.Context, column, where string) ([]log.Facet, error) {
	query := fmt.Sprintf(`
		SELECT %s AS value, count() AS cnt
		FROM otel_logs %s
		GROUP BY value
		ORDER BY cnt DESC
		LIMIT 50
	`, column, where)

	rows, err := r.client.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var facets []log.Facet
	for rows.Next() {
		var f log.Facet
		if err := rows.Scan(&f.Value, &f.Count); err != nil {
			return nil, err
		}
		facets = append(facets, f)
	}
	if facets == nil {
		facets = []log.Facet{}
	}
	return facets, rows.Err()
}
