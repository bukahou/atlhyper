// log_histogram.go 日志按时间桶的条数，与同一段时间里各服务、命名空间、环境的计数。

package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/log"
)

// QueryHistogram 查询直方图（服务端聚合，~30 桶）
func (r *logRepository) QueryHistogram(ctx context.Context, opts repository.LogQueryOptions) (*log.HistogramResult, error) {
	since := sqlpart.SinceSeconds(opts.Since)
	where, args, err := r.buildWhere(since, opts)
	if err != nil {
		return nil, err
	}

	// 绝对时间时基于实际跨度计算桶间隔
	spanSeconds := since
	if opts.StartTime != "" && opts.EndTime != "" {
		if startT, err := time.Parse(time.RFC3339Nano, opts.StartTime); err == nil {
			if endT, err := time.Parse(time.RFC3339Nano, opts.EndTime); err == nil {
				s := int64(endT.Sub(startT).Seconds())
				if s > 0 {
					spanSeconds = s
				}
			}
		}
	}
	interval := log.HistogramStep(spanSeconds)

	query := fmt.Sprintf(`
		SELECT
			toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket,
			SeverityText AS severity,
			count() AS cnt
		FROM otel_logs
		%s
		GROUP BY bucket, severity
		ORDER BY bucket ASC
	`, interval, where)

	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query histogram: %w", err)
	}
	defer rows.Close()

	var buckets []log.HistogramBucket
	for rows.Next() {
		var b log.HistogramBucket
		if err := rows.Scan(&b.Timestamp, &b.Severity, &b.Count); err != nil {
			return nil, fmt.Errorf("scan histogram bucket: %w", err)
		}
		buckets = append(buckets, b)
	}
	if buckets == nil {
		buckets = []log.HistogramBucket{}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("query histogram: %w", err)
	}

	out := &log.HistogramResult{Buckets: buckets, IntervalMs: interval * 1000}
	out.Points, out.Total, out.Levels = log.HistogramPoints(buckets)
	if out.Services, out.Namespaces, out.Environments, err = r.queryHistogramFacets(ctx, where, args); err != nil {
		return nil, err
	}
	if out.ContainerLogs, err = r.countWithheldContainerLogs(ctx, since, opts); err != nil {
		return nil, err
	}
	return out, nil
}

// histogramFacetsQueries 按服务 × 环境、按命名空间 × 环境的条数：与柱图同一个 WHERE（时间窗与筛选条件），同数时按名字排。
// 命名空间的分布与环境的选项出自同一条查询（不多发一条）
func histogramFacetsQueries(where string) (services, namespaces string) {
	services = fmt.Sprintf(`
		SELECT ServiceName, `+sqlpart.EnvExpr("")+` AS env, count() AS cnt
		FROM otel_logs
		%s
		GROUP BY ServiceName, env
		ORDER BY cnt DESC, ServiceName, env
		LIMIT %d`, where, log.MaxHistogramServices)
	namespaces = fmt.Sprintf(`
		SELECT `+sqlpart.ServiceNamespaceExpr("")+` AS ns, `+sqlpart.EnvExpr("")+` AS env, count() AS cnt
		FROM otel_logs
		%s
		GROUP BY ns, env
		ORDER BY cnt DESC, ns, env
		LIMIT %d`, where, log.MaxHistogramNsEnvRows)
	return services, namespaces
}

// queryHistogramFacets 柱图那段时间、同样筛选条件下按服务、按命名空间的条数（日志页左侧的分布）与环境的选项
func (r *logRepository) queryHistogramFacets(ctx context.Context, where string, args []any) ([]log.ServiceEnvCount, []log.NamespaceCount, []log.EnvironmentCount, error) {
	svcQ, nsQ := histogramFacetsQueries(where)
	services := []log.ServiceEnvCount{}
	rows, err := r.client.Query(ctx, svcQ, args...)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("query histogram services: %w", err)
	}
	for rows.Next() {
		var c log.ServiceEnvCount
		if err := rows.Scan(&c.Service, &c.Environment, &c.Count); err != nil {
			rows.Close()
			return nil, nil, nil, fmt.Errorf("scan histogram services: %w", err)
		}
		services = append(services, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, nil, err
	}
	nsRows, err := r.client.Query(ctx, nsQ, args...)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("query histogram namespaces: %w", err)
	}
	defer nsRows.Close()
	var pairs []log.NamespaceEnvCount
	for nsRows.Next() {
		var c log.NamespaceEnvCount
		if err := nsRows.Scan(&c.Namespace, &c.Environment, &c.Count); err != nil {
			return nil, nil, nil, fmt.Errorf("scan histogram namespaces: %w", err)
		}
		pairs = append(pairs, c)
	}
	if err := nsRows.Err(); err != nil {
		return nil, nil, nil, err
	}
	namespaces, envs := log.FoldNamespaceEnvRows(pairs)
	return services, namespaces, envs, nil
}
