// trace_series.go 服务的按桶曲线：一个服务的，与服务列表的迷你曲线。

package query

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
)

// maxServiceSeriesPoints 一个服务的曲线最多读多少个桶；maxServicesSeriesRows 各服务的曲线一共最多读多少行
const (
	maxServiceSeriesPoints = command.MaxHistoryBuckets
	maxServicesSeriesRows  = apm.MaxServicesSeriesRows
)

// seriesBounds 时间窗的起止：给了起止时刻时照用，否则到 now 为止 since 那么长
func seriesBounds(since time.Duration, startTime, endTime string, now time.Time) (time.Time, time.Time) {
	if startTime != "" && endTime != "" {
		if startT, err := time.Parse(time.RFC3339Nano, startTime); err == nil {
			if endT, err := time.Parse(time.RFC3339Nano, endTime); err == nil {
				return startT, endT
			}
		}
	}
	return now.Add(-time.Duration(sqlpart.SinceSeconds(since)) * time.Second), now
}

// GetServiceTimeSeries 一个服务按时间桶的统计（ClickHouse 按需聚合）：桶长随范围变粗（apm.DetailSeriesStep），
// 每个点是那一桶里的请求
func (r *traceRepository) GetServiceTimeSeries(ctx context.Context, service string, scope apm.ServiceScope, since time.Duration, startTime, endTime string, stepSeconds int64) (*apm.ServiceTimeSeries, error) {
	skips := sqlpart.NewScanSkips("GetServiceTimeSeries")
	defer skips.Report()
	step := apm.DetailSeriesStep(traceTimeSec(since, startTime, endTime))
	if stepSeconds > 0 { // 调用方指定格宽（按事件的时间轴取历史时与它的格对齐）
		step = stepSeconds
	}
	from, to := seriesBounds(since, startTime, endTime, time.Now())
	timeConds, timeArgs := traceTimeCondition("Timestamp", since, startTime, endTime)
	conds, args := serviceCond(service, scope)
	conds = append(conds, timeConds...)
	args = append(args, timeArgs...)

	query := fmt.Sprintf(`
		SELECT toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket,
		       count() AS n,
		       1 - countIf(`+serverFailureCond()+`) / count() AS successRate,
		       avg(Duration) / 1e6 AS avgMs,
		       quantiles(0.5, 0.95, 0.99)(Duration) AS qs,
		       qs[1] / 1e6 AS p50Ms,
		       qs[2] / 1e6 AS p95Ms,
		       qs[3] / 1e6 AS p99Ms,
		       `+sqlpart.EstimatedRowsIf(serverFailureCond())+` AS errorCount,
		       `+sqlpart.EstimatedCount("")+` AS estimated
		FROM otel_traces
		WHERE SpanKind = `+apm.SQLSpanKindServer+`
		  AND %s
		GROUP BY bucket
		ORDER BY bucket DESC
		LIMIT %d
	`, step, strings.Join(conds, " AND "), maxServiceSeriesPoints)

	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get service time series: %w", err)
	}
	defer rows.Close()

	out := &apm.ServiceTimeSeries{Service: service, Namespace: scope.Namespace, StepSeconds: step, Points: []apm.TimePoint{}}
	if scope.Env != nil {
		out.Environment = *scope.Env
	}
	for rows.Next() {
		var pt apm.TimePoint
		var n, failed uint64
		var estimated float64
		var qs []float64
		if err := rows.Scan(&pt.Timestamp, &n, &pt.SuccessRate, &pt.AvgMs, &qs, &pt.P50Ms, &pt.P95Ms, &pt.P99Ms, &failed, &estimated); err != nil {
			skips.Add(err)
			continue
		}
		pt.RPS = sqlpart.RoundRPS(estimated / apm.BucketSeconds(pt.Timestamp, step, from, to))
		pt.ErrorCount, pt.Weight = int64(failed), apm.WeightOf(int64(n), estimated)
		pt.SuccessRate = sqlpart.RoundTo(pt.SuccessRate, 4)
		pt.AvgMs = sqlpart.RoundTo(pt.AvgMs, 2)
		pt.P50Ms = sqlpart.RoundTo(pt.P50Ms, 2)
		pt.P95Ms = sqlpart.RoundTo(pt.P95Ms, 2)
		pt.P99Ms = sqlpart.RoundTo(pt.P99Ms, 2)
		out.Points = append(out.Points, pt)
	}
	// 按时间倒序取（截断时留下最新的），给出去时从早到晚
	slices.Reverse(out.Points)
	return out, rows.Err()
}

// servicesSeriesQuery 各服务按时间桶的请求数、成功率、P95（一条查询，按服务、命名空间、环境、桶分组）
func servicesSeriesQuery(step int64, timeConds []string) string {
	return fmt.Sprintf(`
		SELECT ServiceName, `+sqlpart.ServiceNamespaceExpr("")+` AS ns, `+sqlpart.EnvExpr("")+` AS env,
		       toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket,
		       count() AS n,
		       1 - countIf(`+serverFailureCond()+`) / count() AS successRate,
		       quantile(0.95)(Duration) / 1e6 AS p95Ms,
		       `+sqlpart.EstimatedCount("")+` AS estimated
		FROM otel_traces
		WHERE SpanKind = `+apm.SQLSpanKindServer+`
		  AND %s
		GROUP BY ServiceName, ns, env, bucket
		ORDER BY ServiceName, ns, env, bucket
		LIMIT %d
	`, step, strings.Join(timeConds, " AND "), maxServicesSeriesRows+1)
}

// ListServicesTimeSeries 各服务按时间桶的统计（服务列表的迷你曲线，约 30 个点）；行数到了上限时去掉最后一个（可能不全的）服务并标 Truncated
func (r *traceRepository) ListServicesTimeSeries(ctx context.Context, since time.Duration, startTime, endTime string) (*apm.ServicesTimeSeries, error) {
	skips := sqlpart.NewScanSkips("ListServicesTimeSeries")
	defer skips.Report()
	step := apm.ListSeriesStep(traceTimeSec(since, startTime, endTime))
	from, to := seriesBounds(since, startTime, endTime, time.Now())
	conds, args := traceTimeCondition("Timestamp", since, startTime, endTime)
	rows, err := r.client.Query(ctx, servicesSeriesQuery(step, conds), args...)
	if err != nil {
		return nil, fmt.Errorf("list services time series: %w", err)
	}
	defer rows.Close()

	out := &apm.ServicesTimeSeries{StepSeconds: step, Services: []apm.ServiceTimeSeries{}}
	n := 0
	for rows.Next() {
		n++
		if n > maxServicesSeriesRows {
			out.Truncated = true
			break
		}
		var name, ns, env string
		var pt apm.TimePoint
		var count uint64
		var estimated float64
		if err := rows.Scan(&name, &ns, &env, &pt.Timestamp, &count, &pt.SuccessRate, &pt.P95Ms, &estimated); err != nil {
			skips.Add(err)
			continue
		}
		pt.RPS = sqlpart.RoundRPS(estimated / apm.BucketSeconds(pt.Timestamp, step, from, to))
		pt.Weight = apm.WeightOf(int64(count), estimated)
		pt.SuccessRate = sqlpart.RoundTo(pt.SuccessRate, 4)
		pt.P95Ms = sqlpart.RoundTo(pt.P95Ms, 2)
		if k := len(out.Services); k == 0 || out.Services[k-1].Service != name || out.Services[k-1].Namespace != ns || out.Services[k-1].Environment != env {
			out.Services = append(out.Services, apm.ServiceTimeSeries{Service: name, Namespace: ns, Environment: env, StepSeconds: step, Points: []apm.TimePoint{}})
		}
		last := &out.Services[len(out.Services)-1]
		last.Points = append(last.Points, pt)
	}
	if out.Truncated && len(out.Services) > 0 {
		out.Services = out.Services[:len(out.Services)-1]
	}
	return out, rows.Err()
}
