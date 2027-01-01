// trace_services.go 按服务、按接口的聚合统计。

package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
	"AtlHyper/model/machine"
)

// maxListServices 服务列表一次最多几行（命名空间 × 服务 × 环境），远多于正常集群
const maxListServices = 2000

// listServicesQuery 服务端的段按（服务名，命名空间，环境）聚合；带出 K8s 落点（K8s 命名空间、工作负载、任一个 Pod）
func listServicesQuery(sec int64, whereClause string) string {
	return servicesQuery(sec, whereClause, "")
}

// servicesByMinuteQuery 同一条汇总多带每一分钟自己的数：同样的行只扫一遍，请求多的排前面
func servicesByMinuteQuery(sec int64, whereClause string) string {
	return servicesQuery(sec, whereClause, apm.SQLMinuteSums(serverFailureCond()))
}

func servicesQuery(sec int64, whereClause, minutes string) string {
	order := ""
	if minutes != "" {
		minutes, order = ",\n\t\t       "+minutes, "ORDER BY "+sqlpart.OutsideLast("ns")+", spanCount DESC"
	}
	return fmt.Sprintf(`
		SELECT ServiceName,
		       `+sqlpart.ServiceNamespaceExpr("")+` AS ns,
		       `+sqlpart.EnvExpr("")+` AS env,
		       anyLast(`+sqlpart.ResourceAttrExpr("", apm.ResAttrK8sDeployment)+`) AS workload,
		       anyLast(`+sqlpart.K8sNamespaceExpr("")+`) AS k8sNs,
		       anyLast(`+sqlpart.WorkloadRefExpr()+`) AS workloadRef,
		       anyLast(`+sqlpart.ResourceAttrExpr("", apm.ResAttrK8sPod)+`) AS pod,
		       count() AS spanCount,
		       countIf(`+serverFailureCond()+`) AS errorCount,
		       1 - countIf(`+serverFailureCond()+`) / count() AS successRate,
		       avg(Duration) / 1e6 AS avgMs,
		       arrayElement(quantiles(0.50, 0.95, 0.99)(Duration), 1) / 1e6 AS p50Ms,
		       arrayElement(quantiles(0.50, 0.95, 0.99)(Duration), 2) / 1e6 AS p95Ms,
		       arrayElement(quantiles(0.50, 0.95, 0.99)(Duration), 3) / 1e6 AS p99Ms,
		       `+sqlpart.EstimatedCount("")+` AS estimated,
		       estimated / %d AS rps,
		       max(Timestamp) AS latestSpan,
		       maxIf(Timestamp, Duration > %d) AS latestSlow,
		       `+outsideMachinesExpr()+` AS machines%s
		FROM otel_traces
		WHERE %s
		GROUP BY ServiceName, ns, env
		%s
		LIMIT %d
	`, sec, int64(apm.HighP99LatencyMs*time.Millisecond), minutes, whereClause, order, maxListServices)
}

// ListServices 查询服务列表（聚合统计）：一行 =（服务名，命名空间，环境）
func (r *traceRepository) ListServices(ctx context.Context, since time.Duration, startTime, endTime string) ([]apm.APMService, error) {
	where, args := serverSpansWhere(since, startTime, endTime)
	return r.readServices(ctx, listServicesQuery(traceTimeSec(since, startTime, endTime), where), args, false)
}

// ListServicesByMinute 同一条汇总，另带每一分钟自己的数；请求最多的 apm.MaxMinuteServices 个服务带，其余的只有合计
func (r *traceRepository) ListServicesByMinute(ctx context.Context, since time.Duration) ([]apm.APMService, error) {
	where, args := serverSpansWhere(since, "", "")
	return r.readServices(ctx, servicesByMinuteQuery(traceTimeSec(since, "", ""), where), args, true)
}

// serverSpansWhere 这段时间里服务端的段
func serverSpansWhere(since time.Duration, startTime, endTime string) (where string, args []any) {
	conds, args := traceTimeCondition("Timestamp", since, startTime, endTime)
	return strings.Join(append([]string{"SpanKind = " + apm.SQLSpanKindServer}, conds...), " AND "), args
}

func (r *traceRepository) readServices(ctx context.Context, query string, args []any, byMinute bool) ([]apm.APMService, error) {
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	defer rows.Close()

	skips := sqlpart.NewScanSkips("listServices")
	defer skips.Report()
	var result []apm.APMService
	for rows.Next() {
		var s apm.APMService
		var latestSpan, latestSlow time.Time
		var workloadRef string
		var estimated float64
		var minutes, minuteErrors, minuteNs, minuteBuckets, minuteCounts []uint64
		dest := []any{&s.Name, &s.Namespace, &s.Environment, &s.Workload, &s.K8sNamespace, &workloadRef, &s.Pod, &s.SpanCount, &s.ErrorCount,
			&s.SuccessRate, &s.AvgDurationMs, &s.P50Ms, &s.P95Ms, &s.P99Ms, &estimated, &s.RPS, &latestSpan, &latestSlow, &s.Machines}
		if byMinute {
			dest = append(dest, &minutes, &minuteErrors, &minuteNs, &minuteBuckets, &minuteCounts)
		}
		if err := rows.Scan(dest...); err != nil {
			skips.Add(err)
			continue
		}
		if byMinute && len(result) < apm.MaxMinuteServices {
			if s.Minutes, err = apm.MinutesFromSums(minutes, minuteErrors, minuteNs, minuteBuckets, minuteCounts); err != nil {
				skips.Add(err) // 合计照用，只少了每分钟的
			}
		}
		s.WorkloadKind, s.WorkloadName = apm.SplitWorkloadRef(workloadRef)
		s.LatestSpanUnixNano = latestSpan.UnixNano()
		if latestSlow.Unix() > 0 { // 一个慢请求都没有时 maxIf 给的是 1970-01-01
			s.LatestSlowUnixNano = latestSlow.UnixNano()
		}
		s.SuccessRate = sqlpart.RoundTo(s.SuccessRate, 4)
		s.AvgDurationMs = sqlpart.RoundTo(s.AvgDurationMs, 2)
		s.P50Ms = sqlpart.RoundTo(s.P50Ms, 2)
		s.P95Ms = sqlpart.RoundTo(s.P95Ms, 2)
		s.P99Ms = sqlpart.RoundTo(s.P99Ms, 2)
		s.RPS, s.Weight = sqlpart.RoundRPS(s.RPS), apm.WeightOf(s.SpanCount, estimated)
		result = append(result, s)
	}
	if result == nil {
		result = []apm.APMService{}
	}
	apm.DropForwardedPlaces(result)
	return result, rows.Err()
}

// maxListOperations 接口统计一次最多几行（按请求数从多到少）
const maxListOperations = apm.MaxListOperations

// listOperationsQuery 服务端的段按（服务名，命名空间，环境，操作名）聚合：两个命名空间（或两个环境）里同名的服务各算各的
func listOperationsQuery(sec int64, whereClause string) string {
	return fmt.Sprintf(`
		SELECT ServiceName,
		       `+sqlpart.ServiceNamespaceExpr("")+` AS ns,
		       `+sqlpart.EnvExpr("")+` AS env,
		       `+operationExpr()+` AS operation,
		       count() AS spanCount,
		       countIf(`+serverFailureCond()+`) AS errorCount,
		       1 - countIf(`+serverFailureCond()+`) / count() AS successRate,
		       avg(Duration) / 1e6 AS avgMs,
		       quantiles(0.50, 0.95, 0.99)(Duration) AS qs,
		       qs[1] / 1e6 AS p50Ms,
		       qs[2] / 1e6 AS p95Ms,
		       qs[3] / 1e6 AS p99Ms,
		       `+sqlpart.EstimatedCount("")+` AS estimated,
		       estimated / %d AS rps
		FROM otel_traces
		WHERE %s
		GROUP BY ServiceName, ns, env, operation
		ORDER BY `+sqlpart.OutsideLast("ns")+`, spanCount DESC
		LIMIT %d
	`, sec, whereClause, maxListOperations)
}

// ListOperations 查询操作级聚合统计（按服务名、命名空间、环境、操作名）
func (r *traceRepository) ListOperations(ctx context.Context, since time.Duration, startTime, endTime string) ([]apm.OperationStats, error) {
	sec := traceTimeSec(since, startTime, endTime)
	timeConds, timeArgs := traceTimeCondition("Timestamp", since, startTime, endTime)

	whereClause := "SpanKind = " + apm.SQLSpanKindServer
	for _, c := range timeConds {
		whereClause += " AND " + c
	}
	query := listOperationsQuery(sec, whereClause)

	rows, err := r.client.Query(ctx, query, timeArgs...)
	if err != nil {
		return nil, fmt.Errorf("list operations: %w", err)
	}
	defer rows.Close()

	skips := sqlpart.NewScanSkips("listOperations")
	defer skips.Report()
	var result []apm.OperationStats
	for rows.Next() {
		var o apm.OperationStats
		var qs []float64
		var estimated float64
		if err := rows.Scan(
			&o.ServiceName, &o.Namespace, &o.Environment, &o.OperationName, &o.SpanCount, &o.ErrorCount,
			&o.SuccessRate, &o.AvgDurationMs, &qs, &o.P50Ms, &o.P95Ms, &o.P99Ms, &estimated, &o.RPS,
		); err != nil {
			skips.Add(err)
			continue
		}
		o.SuccessRate = sqlpart.RoundTo(o.SuccessRate, 4)
		o.AvgDurationMs = sqlpart.RoundTo(o.AvgDurationMs, 2)
		o.P50Ms = sqlpart.RoundTo(o.P50Ms, 2)
		o.P95Ms = sqlpart.RoundTo(o.P95Ms, 2)
		o.P99Ms = sqlpart.RoundTo(o.P99Ms, 2)
		o.RPS, o.Weight = sqlpart.RoundRPS(o.RPS), apm.WeightOf(o.SpanCount, estimated)
		result = append(result, o)
	}
	if result == nil {
		result = []apm.OperationStats{}
	}
	return result, rows.Err()
}

// maxMachinesOfService 一个服务最多列几台机器
const maxMachinesOfService = 32

// outsideMachinesExpr 这个服务跑在哪几台外面的机器上。集群里的服务也会写 host.name，写的是节点或 Pod，不算
func outsideMachinesExpr() string {
	return fmt.Sprintf("arraySort(groupUniqArrayIf(%d)(%s, startsWith(%s, %s)))",
		maxMachinesOfService, sqlpart.ResourceAttrExpr("", apm.ResAttrHostName), sqlpart.ServiceNamespaceExpr(""), sqlpart.SQLString(machine.OutsideNamespace))
}
