package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
)

// trace_operation.go 一个接口的请求：次数与耗时分布、慢的与失败的那几个。只读这个服务的行（表按服务名排），
// 数的是它自己收到请求的那一段，与接口统计（ListOperations）是同一批。

// operationWhere 一个接口在一段时间里收到的请求
func operationWhere(p command.QueryTracesParams, since time.Duration) ([]string, []any) {
	conds, args := traceTimeCondition("Timestamp", since, p.StartTime, p.EndTime)
	svc, svcArgs := serviceCond(p.Service, p.Scope())
	conds = append(append(conds, svc...), "SpanKind = "+apm.SQLSpanKindServer, operationExpr()+" = ?")
	return conds, append(append(args, svcArgs...), p.Operation)
}

// OperationLatency 一个接口收到的请求的次数、失败、耗时分布；一个请求都没有时为空
func (r *traceRepository) OperationLatency(ctx context.Context, p command.QueryTracesParams, since time.Duration) ([]apm.RequestStats, error) {
	conds, args := operationWhere(p, since)
	query := fmt.Sprintf(`
		SELECT %s
		FROM otel_traces
		WHERE %s
		HAVING n > 0`, requestStatsCols(serverFailureCond()), strings.Join(conds, " AND "))
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("operation latency: %w", err)
	}
	defer rows.Close()
	out := []apm.RequestStats{}
	for rows.Next() {
		var one requestStatsScan
		if err := rows.Scan(one.dest()...); err != nil {
			return nil, fmt.Errorf("operation latency: %w", err)
		}
		stats, err := one.read()
		if err != nil {
			return nil, err
		}
		out = append(out, stats)
	}
	return out, rows.Err()
}

// OperationRequests 一个接口的一个个请求，慢的在前；p.MinDurationMs / p.MaxDurationMs 圈出一段，p.FailedOnly 只要失败的
func (r *traceRepository) OperationRequests(ctx context.Context, p command.QueryTracesParams, limit int, since time.Duration) ([]apm.OperationRequest, error) {
	conds, args := operationWhere(p, since)
	if p.MinDurationMs > 0 {
		conds, args = append(conds, "Duration >= ?"), append(args, int64(p.MinDurationMs*1e6)) // ms → ns
	}
	if p.MaxDurationMs > 0 {
		conds, args = append(conds, "Duration < ?"), append(args, int64(p.MaxDurationMs*1e6))
	}
	if p.FailedOnly { // 先按状态码筛：没出错的段到这里就不用再读属性认是谁的错了
		conds = append(conds, "StatusCode = "+apm.SQLStatusCodeError, serverFailureCond())
	}
	query := fmt.Sprintf(`
		SELECT TraceId, Timestamp, Duration / 1e6 AS durationMs, %s AS failed, %s AS status
		FROM otel_traces
		WHERE %s
		ORDER BY Duration DESC, Timestamp DESC
		LIMIT %d`, "("+serverFailureCond()+")", httpStatusExpr(), strings.Join(conds, " AND "), limit)
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("operation requests: %w", err)
	}
	defer rows.Close()
	out := []apm.OperationRequest{}
	for rows.Next() {
		var one apm.OperationRequest
		var failed uint8
		if err := rows.Scan(&one.TraceID, &one.Timestamp, &one.DurationMs, &failed, &one.Status); err != nil {
			return nil, fmt.Errorf("operation requests: %w", err)
		}
		one.Failed, one.DurationMs = failed > 0, sqlpart.RoundTo(one.DurationMs, 2)
		out = append(out, one)
	}
	return out, rows.Err()
}
