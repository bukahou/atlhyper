// trace_series.go 服务的按桶曲线：一个服务的，与服务列表的迷你曲线。

package query

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// maxServiceSeriesPoints 一个服务的曲线最多读多少个桶；maxServicesSeriesRows 各服务的曲线一共最多读多少行
const (
	maxServiceSeriesPoints = command.MaxHistoryBuckets
	maxServicesSeriesRows  = 6000
)

// detailSeriesStep 服务详情曲线的桶长（秒）：随范围变粗，60–180 个点
func detailSeriesStep(sec int64) int64 {
	switch {
	case sec <= 3600:
		return 60
	case sec <= 21600:
		return 300
	case sec <= 86400:
		return 900
	case sec <= 604800:
		return 3600
	default:
		return 14400
	}
}

// listSeriesSteps 服务列表迷你曲线可取的桶长（秒）：取整的分钟、小时，页面写得出「每点 6 小时」
var listSeriesSteps = []int64{60, 120, 300, 600, 900, 1800, 3600, 7200, 10800, 21600, 43200, 86400}

// listSeriesStep 服务列表迷你曲线的桶长（秒）：不少于范围的 1/30（不超过约 30 个点）的最短一档
func listSeriesStep(sec int64) int64 {
	for _, step := range listSeriesSteps {
		if step*30 >= sec {
			return step
		}
	}
	return listSeriesSteps[len(listSeriesSteps)-1]
}

// seriesBounds 时间窗的起止：给了起止时刻时照用，否则到 now 为止 since 那么长
func seriesBounds(since time.Duration, startTime, endTime string, now time.Time) (time.Time, time.Time) {
	if startTime != "" && endTime != "" {
		if startT, err := time.Parse(time.RFC3339Nano, startTime); err == nil {
			if endT, err := time.Parse(time.RFC3339Nano, endTime); err == nil {
				return startT, endT
			}
		}
	}
	return now.Add(-time.Duration(sinceSeconds(since)) * time.Second), now
}

// bucketSeconds 一个桶在 [from, to] 里实际覆盖的秒数（至少 1 秒）：每秒请求数的分母
func bucketSeconds(bucket time.Time, step int64, from, to time.Time) float64 {
	lo, hi := bucket, bucket.Add(time.Duration(step)*time.Second)
	if from.After(lo) {
		lo = from
	}
	if to.Before(hi) {
		hi = to
	}
	if s := hi.Sub(lo).Seconds(); s > 1 {
		return s
	}
	return 1
}

// GetServiceTimeSeries 一个服务按时间桶的统计（ClickHouse 按需聚合）：桶长随范围变粗（detailSeriesStep），
// 每个点是那一桶里的请求
func (r *traceRepository) GetServiceTimeSeries(ctx context.Context, service string, scope apm.ServiceScope, since time.Duration, startTime, endTime string, stepSeconds int64) (*apm.ServiceTimeSeries, error) {
	skips := newScanSkips("GetServiceTimeSeries")
	defer skips.report()
	step := detailSeriesStep(traceTimeSec(since, startTime, endTime))
	if stepSeconds > 0 { // 调用方指定格宽（按事件的时间轴取历史时与它的格对齐）
		step = stepSeconds
	}
	from, to := seriesBounds(since, startTime, endTime, time.Now())
	timeConds, timeArgs := traceTimeCondition("Timestamp", since, startTime, endTime)
	conds, args := serviceEnvCond(service, scope.Namespace, scope.Env)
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
		       countIf(`+serverFailureCond()+`) AS errorCount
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
		var n uint64
		var qs []float64
		if err := rows.Scan(&pt.Timestamp, &n, &pt.SuccessRate, &pt.AvgMs, &qs, &pt.P50Ms, &pt.P95Ms, &pt.P99Ms, &pt.ErrorCount); err != nil {
			skips.add(err)
			continue
		}
		pt.RPS = roundRPS(float64(n) / bucketSeconds(pt.Timestamp, step, from, to))
		pt.SuccessRate = roundTo(pt.SuccessRate, 4)
		pt.AvgMs = roundTo(pt.AvgMs, 2)
		pt.P50Ms = roundTo(pt.P50Ms, 2)
		pt.P95Ms = roundTo(pt.P95Ms, 2)
		pt.P99Ms = roundTo(pt.P99Ms, 2)
		out.Points = append(out.Points, pt)
	}
	// 按时间倒序取（截断时留下最新的），给出去时从早到晚
	slices.Reverse(out.Points)
	return out, rows.Err()
}

// servicesSeriesQuery 各服务按时间桶的请求数、成功率、P95（一条查询，按服务、命名空间、环境、桶分组）
func servicesSeriesQuery(step int64, timeConds []string) string {
	return fmt.Sprintf(`
		SELECT ServiceName, `+serviceNamespaceExpr("")+` AS ns, `+envExpr("")+` AS env,
		       toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket,
		       count() AS n,
		       1 - countIf(`+serverFailureCond()+`) / count() AS successRate,
		       quantile(0.95)(Duration) / 1e6 AS p95Ms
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
	skips := newScanSkips("ListServicesTimeSeries")
	defer skips.report()
	step := listSeriesStep(traceTimeSec(since, startTime, endTime))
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
		if err := rows.Scan(&name, &ns, &env, &pt.Timestamp, &count, &pt.SuccessRate, &pt.P95Ms); err != nil {
			skips.add(err)
			continue
		}
		pt.RPS = roundRPS(float64(count) / bucketSeconds(pt.Timestamp, step, from, to))
		pt.SuccessRate = roundTo(pt.SuccessRate, 4)
		pt.P95Ms = roundTo(pt.P95Ms, 2)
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
