// log_summary.go 快照里的日志概况：总数、各级别、最多的服务、各命名空间，与每个服务的错误条数。

package query

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/log"
)

// 日志概要的统计口径：时间窗与「什么算 ERROR」。总的 ERROR 计数（SeverityCounts["ERROR"]）与按服务的
// 错误数都由这两段拼出，同一批日志在两处的数才对得上
var logSummaryWindow = fmt.Sprintf("Timestamp >= now() - INTERVAL %d SECOND", int64(log.SummaryWindow.Seconds()))

// logOfService 说得出是哪个服务的日志。概况只数这些：从容器标准输出收来的没有服务名（采集器只知道是哪个容器打的），
// 数进来的话，数据库、中间件打几行 ERROR、WARN，集群的「错误日志变多」就会响，而按服务的清单里又找不到是谁
const logOfService = "ServiceName != ''"

// logOfContainer 从容器的标准输出收来的日志：与 logOfService 正好分成两半
const logOfContainer = "ServiceName = ''"

// logErrorCondition 什么算错误：取自 model/log 的级别类别表（与筛选、计数同一份）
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

// logInCluster 集群里的应用的。跑在外面的机器上的应用也写进这张表：集群的合计、按服务名记的最新时刻不数它们，
// 免得外面的狂打日志算成集群出了事、同名的把集群里断了的日志盖住。它们自己的在 serviceErrorsQuery 里，按命名空间分得开
var logInCluster = "NOT " + sqlpart.OutsideLast(sqlpart.ServiceNamespaceExpr(""))

// logSummaryAggQuery 日志概要的聚合：总数 + 各级别计数 + 最新时间，只数说得出服务的
var logSummaryAggQuery = `
		SELECT count() AS total,
		       countIf(` + logErrorCondition + `) AS errors,
		       countIf(` + severityInSQL("warn") + `) AS warns,
		       countIf(SeverityText = 'INFO') AS infos,
		       countIf(SeverityText = 'DEBUG') AS debugs,
		       max(Timestamp) AS latest_at
		FROM otel_logs
		WHERE ` + logSummaryWindow + ` AND ` + logOfService + ` AND ` + logInCluster + `
	`

// logTopServicesQuery 按服务的日志量与最新一条的时间（同一时间窗、同一次分组），从多到少、同数按名字排，最多 log.MaxLogServices 个：
// 前 log.MaxTopServices 个是 TopServices，各服务的最新时刻是 ServiceLatest（主控按服务记日志平时最长的空档）。
// max(Timestamp) 用的是窗口条件本来就读的列，读的行与只数条数时相同
var logTopServicesQuery = `
		SELECT ServiceName, count() AS cnt, max(Timestamp) AS latest_at
		FROM otel_logs
		WHERE ` + logSummaryWindow + ` AND ` + logOfService + ` AND ` + logInCluster + `
		GROUP BY ServiceName
		ORDER BY cnt DESC, ServiceName
		LIMIT ` + strconv.Itoa(log.MaxLogServices) + `
	`

// maxLogNamespaces 日志概要里按命名空间的条数最多带几个命名空间
const maxLogNamespaces = 20

// logNamespacesQuery 按命名空间的日志条数（命名空间与 APM 服务同一取法），同数时按名字排。没有服务名的也数：这里看的是收到了哪些
var logNamespacesQuery = `
		SELECT ` + sqlpart.ServiceNamespaceExpr("") + ` AS ns, count() AS cnt
		FROM otel_logs
		WHERE ` + logSummaryWindow + `
		GROUP BY ns
		ORDER BY cnt DESC, ns
		LIMIT ` + strconv.Itoa(maxLogNamespaces) + `
	`

// logMinuteCounts 第几分钟（从纪元起）→ 条数
const logMinuteCounts = "sumMap([toUInt64(intDiv(toUnixTimestamp64Nano(Timestamp), 60000000000))], [toUInt64(1)])"

// serviceErrorsQuery 按服务的 ERROR 日志数：错误数最多的前 log.MaxServiceErrors 个服务，同数时按名字排（截断处稳定）。
// 命名空间、环境与 APM 服务同一取法，主控据此拼服务实体键（同名服务两个环境是两行）；没有服务名的日志归不到任何服务，不计入。
// 每一分钟自己的条数在同一次分组里一起数：读的行与列不变
var serviceErrorsQuery = `
		SELECT ServiceName, ` + sqlpart.ServiceNamespaceExpr("") + ` AS ns, ` + sqlpart.EnvExpr("") + ` AS env, count() AS errors,
		       tupleElement(` + logMinuteCounts + `, 1) AS minutes, tupleElement(` + logMinuteCounts + `, 2) AS minuteCounts
		FROM otel_logs
		WHERE ` + logSummaryWindow + ` AND ` + logErrorCondition + ` AND ` + logOfService + `
		GROUP BY ServiceName, ns, env
		ORDER BY ` + sqlpart.OutsideLast("ns") + `, errors DESC, ServiceName, ns, env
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
	summary.ServiceErrorsAt = time.Now().UTC()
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

	skips := sqlpart.NewScanSkips("logTopServices")
	defer skips.Report()
	summary.TopServices = []log.ServiceCount{}
	summary.ServiceLatest = []log.ServiceLatest{}
	for rows.Next() {
		var sc log.ServiceCount
		var latest time.Time
		if err := rows.Scan(&sc.Service, &sc.Count, &latest); err != nil {
			skips.Add(err)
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
	skips := sqlpart.NewScanSkips("logNamespaces")
	defer skips.Report()
	result := []log.NamespaceCount{}
	for rows.Next() {
		var nc log.NamespaceCount
		if err := rows.Scan(&nc.Namespace, &nc.Count); err != nil {
			skips.Add(err)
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

	skips := sqlpart.NewScanSkips("queryServiceErrors")
	defer skips.Report()
	return scanServiceErrors(rows, skips)
}

// scanServiceErrors 逐行读出按服务的错误数，解析不了的行跳过并记入 skips。
// 查询成功但没有行时返回空切片：空 = 没有服务出错，nil 留给「没有这项数据」（旧版 Agent）
func scanServiceErrors(rows sdk.Rows, skips *sqlpart.ScanSkips) ([]log.ServiceErrorCount, error) {
	result := []log.ServiceErrorCount{}
	for rows.Next() {
		var se log.ServiceErrorCount
		var minutes, counts []uint64
		if err := rows.Scan(&se.Service, &se.Namespace, &se.Environment, &se.Count, &minutes, &counts); err != nil {
			skips.Add(err)
			continue
		}
		for i := range min(len(minutes), len(counts)) {
			se.Minutes = append(se.Minutes, log.MinuteCount{Start: int64(minutes[i]) * 60, Count: int64(counts[i])})
		}
		result = append(result, se)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
