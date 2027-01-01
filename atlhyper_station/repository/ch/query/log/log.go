package log

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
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

// QueryLogs 查询日志（主查询 + 总数；只要应用日志时另数没给的容器日志）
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

	// 并行执行 3 类查询
	type logsResult struct {
		entries []log.Entry
		err     error
	}
	type countResult struct {
		total int64
		err   error
	}

	logsCh := make(chan logsResult, 1)
	countCh := make(chan countResult, 1)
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

	// 只要应用日志时，没给的容器日志有几条
	go func() {
		n, err := r.countWithheldContainerLogs(ctx, since, opts)
		withheldCh <- withheldResult{n, err}
	}()

	lr := <-logsCh
	cr := <-countCh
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

	return &log.QueryResult{Logs: lr.entries, Total: cr.total, ContainerLogs: wr.n}, nil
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
