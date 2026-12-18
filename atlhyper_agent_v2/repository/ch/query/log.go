package query

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/log"
)

// logRepository Log 查询仓库
type logRepository struct {
	client sdk.ClickHouseClient
}

// NewLogQueryRepository 创建 Log 查询仓库
func NewLogQueryRepository(client sdk.ClickHouseClient) repository.LogQueryRepository {
	return &logRepository{client: client}
}

// QueryLogs 查询日志（主查询 + 总数 + Facets）
func (r *logRepository) QueryLogs(ctx context.Context, opts repository.LogQueryOptions) (*log.QueryResult, error) {
	if opts.Limit <= 0 {
		opts.Limit = 50
	}
	if opts.Limit > 500 {
		opts.Limit = 500
	}

	since := sinceSeconds(opts.Since)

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
	type facetsResult struct {
		facets log.Facets
		err    error
	}

	logsCh := make(chan logsResult, 1)
	countCh := make(chan countResult, 1)
	facetsCh := make(chan facetsResult, 1)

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

	lr := <-logsCh
	cr := <-countCh
	fr := <-facetsCh

	if lr.err != nil {
		return nil, fmt.Errorf("query logs: %w", lr.err)
	}
	if cr.err != nil {
		return nil, fmt.Errorf("query count: %w", cr.err)
	}

	result := &log.QueryResult{
		Logs:  lr.entries,
		Total: cr.total,
	}
	if fr.err == nil {
		result.Facets = fr.facets
	}

	return result, nil
}

// buildWhere 构建 WHERE 子句和参数
// 起止时间解析失败时返回错误：不能退化成没有时间条件的全表扫描
func (r *logRepository) buildWhere(since int64, opts repository.LogQueryOptions) (string, []any, error) {
	var conditions []string
	var args []any

	// 绝对时间范围（brush 选区）优先于相对时间
	// 前端传 ISO 8601 字符串，需解析为 time.Time 以兼容 ClickHouse DateTime64(9)
	if opts.StartTime != "" && opts.EndTime != "" {
		startT, err := time.Parse(time.RFC3339Nano, opts.StartTime)
		if err != nil {
			return "", nil, fmt.Errorf("start_time 不是 RFC 3339 时间: %w", err)
		}
		endT, err := time.Parse(time.RFC3339Nano, opts.EndTime)
		if err != nil {
			return "", nil, fmt.Errorf("end_time 不是 RFC 3339 时间: %w", err)
		}
		conditions = append(conditions, "Timestamp >= ?", "Timestamp <= ?")
		args = append(args, startT, endT)
	} else if opts.TraceId == "" {
		// 有 TraceId 时跳过时间条件（TraceId 是精确匹配，不需要时间窗口限制）
		conditions = append(conditions, fmt.Sprintf("Timestamp >= now() - INTERVAL %d SECOND", since))
	}

	if opts.Query != "" {
		conditions = append(conditions, "Body LIKE ?")
		args = append(args, "%"+opts.Query+"%")
	}
	if opts.Service != "" {
		conditions = append(conditions, "ServiceName = ?")
		args = append(args, opts.Service)
	}
	if opts.Namespace != "" {
		conditions = append(conditions, serviceNamespaceExpr("")+" = ?")
		args = append(args, opts.Namespace)
	}
	if opts.Env != nil {
		conditions = append(conditions, envExpr("")+" = ?")
		args = append(args, *opts.Env)
	}
	if len(opts.ExcludeNamespaces) > 0 {
		conditions = append(conditions, serviceNamespaceExpr("")+" NOT IN ("+strings.TrimSuffix(strings.Repeat("?, ", len(opts.ExcludeNamespaces)), ", ")+")")
		for _, ns := range opts.ExcludeNamespaces {
			args = append(args, ns)
		}
	}
	if opts.Level != "" {
		// 级别按类别展开（选「错误」= ERROR、SEVERE、FATAL 与 CRITICAL），与各处的错误计数同一张表
		// 「其他」= 不属于三类的（含没写级别的空串），与计数的归类同一张表
		op, sevs := "IN", log.SeveritiesOf(opts.Level)
		if strings.EqualFold(opts.Level, log.LevelOther) {
			op, sevs = "NOT IN", log.ClassifiedSeverities()
		}
		conditions = append(conditions, "SeverityText "+op+" ("+strings.TrimSuffix(strings.Repeat("?, ", len(sevs)), ", ")+")")
		for _, s := range sevs {
			args = append(args, s)
		}
	}
	if opts.Scope != "" {
		conditions = append(conditions, "ScopeName = ?")
		args = append(args, opts.Scope)
	}
	if opts.TraceId != "" {
		conditions = append(conditions, "TraceId = ?")
		args = append(args, opts.TraceId)
	}
	if opts.SpanId != "" {
		conditions = append(conditions, "SpanId = ?")
		args = append(args, opts.SpanId)
	}

	if len(conditions) == 0 {
		return "", args, nil
	}
	return "WHERE " + strings.Join(conditions, " AND "), args, nil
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

// 日志概要的统计口径：时间窗与「什么算 ERROR」。总的 ERROR 计数（SeverityCounts["ERROR"]）与按服务的
// 错误数都由这两段拼出，同一批日志在两处的数才对得上
var logSummaryWindow = fmt.Sprintf("Timestamp >= now() - INTERVAL %d SECOND", int64(log.SummaryWindow.Seconds()))

// logErrorCondition 什么算错误：取自 model_v3/log 的级别类别表（与筛选、计数同一份）
var logErrorCondition = severityInSQL("error")

// logExceptionLevelCondition 记异常的日志认哪些级别：WARN 及以上（约定建议调用一侧的异常记 WARN、服务一侧的记 ERROR）
var logExceptionLevelCondition = severityInSQL(log.LevelError, log.LevelWarn)

// severityInSQL 一个或几个级别类别写成 SeverityText IN ('A', 'B')（取值来自固定的类别表，不来自请求）
func severityInSQL(levels ...string) string {
	var quoted []string
	for _, level := range levels {
		for _, s := range log.SeveritiesOf(level) {
			quoted = append(quoted, "'"+s+"'")
		}
	}
	return "SeverityText IN (" + strings.Join(quoted, ", ") + ")"
}

// logSummaryAggQuery 日志概要的聚合：总数 + 各级别计数 + 最新时间
var logSummaryAggQuery = `
		SELECT count() AS total,
		       countIf(` + logErrorCondition + `) AS errors,
		       countIf(` + severityInSQL("warn") + `) AS warns,
		       countIf(SeverityText = 'INFO') AS infos,
		       countIf(SeverityText = 'DEBUG') AS debugs,
		       max(Timestamp) AS latest_at
		FROM otel_logs
		WHERE ` + logSummaryWindow + `
	`

// logTopServicesQuery 按服务的日志量与最新一条的时间（同一时间窗、同一次分组），从多到少、同数按名字排，最多 log.MaxLogServices 个：
// 前 log.MaxTopServices 个是 TopServices，各服务的最新时刻是 ServiceLatest（主控按服务记日志平时最长的空档）。
// max(Timestamp) 用的是窗口条件本来就读的列，读的行与只数条数时相同
var logTopServicesQuery = `
		SELECT ServiceName, count() AS cnt, max(Timestamp) AS latest_at
		FROM otel_logs
		WHERE ` + logSummaryWindow + `
		GROUP BY ServiceName
		ORDER BY cnt DESC, ServiceName
		LIMIT ` + strconv.Itoa(log.MaxLogServices) + `
	`

// maxLogNamespaces 日志概要里按命名空间的条数最多带几个命名空间
const maxLogNamespaces = 20

// logNamespacesQuery 按命名空间的日志条数（命名空间与 APM 服务同一取法），同数时按名字排
var logNamespacesQuery = `
		SELECT ` + serviceNamespaceExpr("") + ` AS ns, count() AS cnt
		FROM otel_logs
		WHERE ` + logSummaryWindow + `
		GROUP BY ns
		ORDER BY cnt DESC, ns
		LIMIT ` + strconv.Itoa(maxLogNamespaces) + `
	`

// serviceErrorsQuery 按服务的 ERROR 日志数：错误数最多的前 log.MaxServiceErrors 个服务，同数时按名字排（截断处稳定）。
// 命名空间、环境与 APM 服务同一取法，主控据此拼服务实体键（同名服务两个环境是两行）；没有服务名的日志归不到任何服务，不计入
var serviceErrorsQuery = `
		SELECT ServiceName, ` + serviceNamespaceExpr("") + ` AS ns, ` + envExpr("") + ` AS env, count() AS errors
		FROM otel_logs
		WHERE ` + logSummaryWindow + ` AND ` + logErrorCondition + ` AND ServiceName != ''
		GROUP BY ServiceName, ns, env
		ORDER BY errors DESC, ServiceName, ns, env
		LIMIT ` + strconv.Itoa(log.MaxServiceErrors) + `
	`

// GetSummary 获取日志统计摘要（log.SummaryWindow 窗口）
func (r *logRepository) GetSummary(ctx context.Context) (*log.Summary, error) {
	summary := &log.Summary{
		SeverityCounts: make(map[string]int64),
	}

	// 聚合查询：总数 + 各级别计数 + 最新时间
	var total, errors, warns, infos, debugs int64
	var latestAt time.Time
	err := r.client.QueryRow(ctx, logSummaryAggQuery).Scan(&total, &errors, &warns, &infos, &debugs, &latestAt)
	if err != nil {
		return nil, fmt.Errorf("query log summary: %w", err)
	}

	summary.TotalEntries = total
	// 窗口里没有日志时 max(Timestamp) 是纪元起点（1970-01-01），不是「最新一条」
	if total > 0 && latestAt.Unix() > 0 {
		at := latestAt.UTC()
		summary.LatestAt = &at
	}
	if errors > 0 {
		summary.SeverityCounts["ERROR"] = errors
	}
	if warns > 0 {
		summary.SeverityCounts["WARN"] = warns
	}
	if infos > 0 {
		summary.SeverityCounts["INFO"] = infos
	}
	if debugs > 0 {
		summary.SeverityCounts["DEBUG"] = debugs
	}

	// 按服务的错误数（口径同上面的 ERROR 计数）
	serviceErrors, err := r.queryServiceErrors(ctx)
	if err != nil {
		return nil, fmt.Errorf("日志按服务错误数查询: %w", err)
	}
	summary.ServiceErrors = serviceErrors

	// 按服务：日志量最多的几个 + 各服务最新一条的时间
	rows, err := r.client.Query(ctx, logTopServicesQuery)
	if err != nil {
		return nil, fmt.Errorf("日志 Top 服务查询: %w", err)
	}
	defer rows.Close()

	skips := newScanSkips("logTopServices")
	defer skips.report()
	summary.TopServices = []log.ServiceCount{}
	summary.ServiceLatest = []log.ServiceLatest{}
	for rows.Next() {
		var sc log.ServiceCount
		var latest time.Time
		if err := rows.Scan(&sc.Service, &sc.Count, &latest); err != nil {
			skips.add(err)
			continue
		}
		if len(summary.TopServices) < log.MaxTopServices {
			summary.TopServices = append(summary.TopServices, sc)
		}
		if sc.Service != "" && latest.Unix() > 0 {
			summary.ServiceLatest = append(summary.ServiceLatest, log.ServiceLatest{Service: sc.Service, LatestAt: latest.UTC()})
		}
	}

	byNamespace, err := r.queryLogNamespaces(ctx)
	if err != nil {
		return nil, fmt.Errorf("日志按命名空间查询: %w", err)
	}
	summary.ByNamespace = byNamespace

	return summary, nil
}

// queryLogNamespaces 按命名空间的日志条数；查询成功但没有行时返回空切片
func (r *logRepository) queryLogNamespaces(ctx context.Context) ([]log.NamespaceCount, error) {
	rows, err := r.client.Query(ctx, logNamespacesQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	skips := newScanSkips("logNamespaces")
	defer skips.report()
	result := []log.NamespaceCount{}
	for rows.Next() {
		var nc log.NamespaceCount
		if err := rows.Scan(&nc.Namespace, &nc.Count); err != nil {
			skips.add(err)
			continue
		}
		result = append(result, nc)
	}
	return result, rows.Err()
}

// queryServiceErrors 按服务的 ERROR 日志数（serviceErrorsQuery）
func (r *logRepository) queryServiceErrors(ctx context.Context) ([]log.ServiceErrorCount, error) {
	rows, err := r.client.Query(ctx, serviceErrorsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	skips := newScanSkips("queryServiceErrors")
	defer skips.report()
	return scanServiceErrors(rows, skips)
}

// scanServiceErrors 逐行读出按服务的错误数，解析不了的行跳过并记入 skips。
// 查询成功但没有行时返回空切片：空 = 没有服务出错，nil 留给「没有这项数据」（旧版 Agent）
func scanServiceErrors(rows *sql.Rows, skips *scanSkips) ([]log.ServiceErrorCount, error) {
	result := []log.ServiceErrorCount{}
	for rows.Next() {
		var se log.ServiceErrorCount
		if err := rows.Scan(&se.Service, &se.Namespace, &se.Environment, &se.Count); err != nil {
			skips.add(err)
			continue
		}
		result = append(result, se)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
