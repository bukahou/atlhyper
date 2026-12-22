// log_histogram.go 日志按时间桶的条数，与同一段时间里各服务、命名空间、环境的计数。

package query

import (
	"context"
	"fmt"
	"sort"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/log"
)

// QueryHistogram 查询直方图（服务端聚合，~30 桶）
func (r *logRepository) QueryHistogram(ctx context.Context, opts repository.LogQueryOptions) (*log.HistogramResult, error) {
	since := sinceSeconds(opts.Since)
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
	interval := histogramBucketSeconds(spanSeconds)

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
	out.Points, out.Total, out.Levels = histogramPoints(buckets)
	if out.Services, out.Namespaces, out.Environments, err = r.queryHistogramFacets(ctx, where, args); err != nil {
		return nil, err
	}
	return out, nil
}

// 柱图旁边的分布最多带几个（服务，环境）、几个命名空间；命名空间 × 环境最多取几行（命名空间与环境的选项都从这些行合成）
const (
	maxHistogramServices   = 10
	maxHistogramNamespaces = 20
	maxHistogramNsEnvRows  = 100
)

// histogramFacetsQueries 按服务 × 环境、按命名空间 × 环境的条数：与柱图同一个 WHERE（时间窗与筛选条件），同数时按名字排。
// 命名空间的分布与环境的选项出自同一条查询（不多发一条）
func histogramFacetsQueries(where string) (services, namespaces string) {
	services = fmt.Sprintf(`
		SELECT ServiceName, `+envExpr("")+` AS env, count() AS cnt
		FROM otel_logs
		%s
		GROUP BY ServiceName, env
		ORDER BY cnt DESC, ServiceName, env
		LIMIT %d`, where, maxHistogramServices)
	namespaces = fmt.Sprintf(`
		SELECT `+serviceNamespaceExpr("")+` AS ns, `+envExpr("")+` AS env, count() AS cnt
		FROM otel_logs
		%s
		GROUP BY ns, env
		ORDER BY cnt DESC, ns, env
		LIMIT %d`, where, maxHistogramNsEnvRows)
	return services, namespaces
}

// nsEnvCount 命名空间 × 环境的一行
type nsEnvCount struct {
	namespace, env string
	count          int64
}

// foldNamespaceEnvRows 命名空间 × 环境的行合成命名空间的分布（最多 maxHistogramNamespaces 个）与环境的选项，都从多到少、同数按名字
func foldNamespaceEnvRows(rows []nsEnvCount) ([]log.NamespaceCount, []log.EnvironmentCount) {
	byNs, byEnv := map[string]int64{}, map[string]int64{}
	for _, r := range rows {
		byNs[r.namespace] += r.count
		byEnv[r.env] += r.count
	}
	namespaces := make([]log.NamespaceCount, 0, len(byNs))
	for ns, n := range byNs {
		namespaces = append(namespaces, log.NamespaceCount{Namespace: ns, Count: n})
	}
	sort.Slice(namespaces, func(i, j int) bool {
		if namespaces[i].Count != namespaces[j].Count {
			return namespaces[i].Count > namespaces[j].Count
		}
		return namespaces[i].Namespace < namespaces[j].Namespace
	})
	if len(namespaces) > maxHistogramNamespaces {
		namespaces = namespaces[:maxHistogramNamespaces]
	}
	envs := make([]log.EnvironmentCount, 0, len(byEnv))
	for env, n := range byEnv {
		envs = append(envs, log.EnvironmentCount{Environment: env, Count: n})
	}
	sort.Slice(envs, func(i, j int) bool {
		if envs[i].Count != envs[j].Count {
			return envs[i].Count > envs[j].Count
		}
		return envs[i].Environment > envs[j].Environment // 同数时有名字的在前，未标环境（空串）排后
	})
	return namespaces, envs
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
	var pairs []nsEnvCount
	for nsRows.Next() {
		var c nsEnvCount
		if err := nsRows.Scan(&c.namespace, &c.env, &c.count); err != nil {
			return nil, nil, nil, fmt.Errorf("scan histogram namespaces: %w", err)
		}
		pairs = append(pairs, c)
	}
	if err := nsRows.Err(); err != nil {
		return nil, nil, nil, err
	}
	namespaces, envs := foldNamespaceEnvRows(pairs)
	return services, namespaces, envs, nil
}

// histogramPoints 把（时间, 级别, 条数）的桶按时间合成一点一行，并算出总数与各级别条数
func histogramPoints(buckets []log.HistogramBucket) ([]log.HistogramPoint, int64, log.LevelCounts) {
	points := []log.HistogramPoint{}
	index := map[int64]int{}
	var total int64
	var levels log.LevelCounts
	for _, b := range buckets {
		key := b.Timestamp.UnixMilli()
		i, ok := index[key]
		if !ok {
			i = len(points)
			index[key] = i
			points = append(points, log.HistogramPoint{Timestamp: b.Timestamp})
		}
		points[i].Add(b.Severity, b.Count)
		levels.Add(b.Severity, b.Count)
		total += b.Count
	}
	sort.Slice(points, func(i, j int) bool { return points[i].Timestamp.Before(points[j].Timestamp) })
	return points, total, levels
}

// histogramBucketSeconds 自适应桶间隔：目标 ~30 桶，最小 10 秒
func histogramBucketSeconds(sinceSeconds int64) int64 {
	interval := sinceSeconds / 30
	if interval < 10 {
		interval = 10
	}
	return interval
}
