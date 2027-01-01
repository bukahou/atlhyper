// probe_buckets.go 外部探测按时间桶的次数、各阶段耗时与耗时分布。

package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/probe"
)

func buildProbeBucketCountQuery(where string, bucketSec int64) string {
	return fmt.Sprintf(`
		SELECT Attributes['%[1]s'] AS host,
		       toStartOfInterval(TimeUnix, INTERVAL %[2]d SECOND) AS t,
		       count() AS n,
		       countIf(Attributes['%[3]s'] = '2xx') AS c2,
		       countIf(Attributes['%[3]s'] = '3xx') AS c3,
		       countIf(Attributes['%[3]s'] = '4xx') AS c4,
		       countIf(Attributes['%[3]s'] = '5xx') AS c5,
		       countIf(Attributes['%[4]s'] != '') AS errs
		FROM otel_metrics_gauge
		WHERE %[5]s
		GROUP BY host, t
		ORDER BY host, t
		LIMIT %[6]d`,
		metricnames.ProbeAttrHost, bucketSec, metricnames.ProbeAttrStatusClass, metricnames.ProbeAttrErrorType, where, probeRowLimit)
}

func buildProbeBucketPhaseQuery(where string, bucketSec int64) string {
	return fmt.Sprintf(`
		SELECT Attributes['%s'] AS host,
		       toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS t,
		       Attributes['%s'] AS phase,
		       avg(Value) AS v
		FROM otel_metrics_gauge
		WHERE %s
		GROUP BY host, t, phase
		LIMIT %d`,
		metricnames.ProbeAttrHost, bucketSec, metricnames.ProbeAttrPhase, where, probeRowLimit)
}

// Buckets 见 ProbeQueryRepository
func (r *probeRepository) Buckets(ctx context.Context, clusterID, host string, rng repository.ProbeRange, bucket time.Duration, withPhases bool) ([]probe.HostBuckets, error) {
	skips := sqlpart.NewScanSkips("probeBuckets")
	defer skips.Report()
	bucketSec := int64(bucket / time.Second)
	if bucketSec <= 0 {
		return nil, fmt.Errorf("bucket 须为正")
	}
	hostFilter := func(where string, args []any) (string, []any) {
		if host == "" {
			return where, args
		}
		return where + fmt.Sprintf(" AND Attributes['%s'] = ?", metricnames.ProbeAttrHost), append(args, host)
	}

	type key struct {
		host string
		at   time.Time
	}
	cells := map[key]*probe.Bucket{}
	var order []key
	where, args := hostFilter(probeRangeWhere(metricnames.ProbeMetricStatus, clusterID, rng))
	rows, err := r.client.Query(ctx, buildProbeBucketCountQuery(where, bucketSec), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe buckets: %w", err)
	}
	for rows.Next() {
		var h string
		var at time.Time
		var b probe.Bucket
		if err := rows.Scan(&h, &at, &b.Count, &b.Class2, &b.Class3, &b.Class4, &b.Class5, &b.Errors); err != nil {
			skips.Add(err)
			continue
		}
		b.At = at.UTC().Format(time.RFC3339)
		k := key{h, at}
		cells[k] = &b
		order = append(order, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read probe buckets: %w", err)
	}

	if withPhases {
		where, args = hostFilter(probeRangeWhere(metricnames.ProbeMetricDuration, clusterID, rng))
		rows, err = r.client.Query(ctx, buildProbeBucketPhaseQuery(where, bucketSec), args...)
		if err != nil {
			return nil, fmt.Errorf("query probe bucket phases: %w", err)
		}
		for rows.Next() {
			var h, phase string
			var at time.Time
			var v float64
			if err := rows.Scan(&h, &at, &phase, &v); err != nil {
				skips.Add(err)
				continue
			}
			if b := cells[key{h, at}]; b != nil {
				setPhase(&b.Phases, &b.TotalMs, phase, v)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("read probe bucket phases: %w", err)
		}
	}
	// 行已按域名、时间排好：相邻的同一个域名归一组
	out := []probe.HostBuckets{}
	for _, k := range order {
		if len(out) == 0 || out[len(out)-1].Host != k.host {
			out = append(out, probe.HostBuckets{Host: k.host, Buckets: []probe.Bucket{}})
		}
		last := &out[len(out)-1]
		last.Buckets = append(last.Buckets, *cells[k])
	}
	return out, nil
}

// buildProbeDurationsQuery 每个域名（每段）总耗时落在各边界以内的次数、总次数与耗时之和；边界作为参数
func buildProbeDurationsQuery(where string, bounds int, bucket time.Duration) string {
	cols := make([]string, bounds)
	for i := range cols {
		cols[i] = "countIf(Value <= ?)"
	}
	return fmt.Sprintf(`
		SELECT Attributes['%[1]s'] AS host, %[2]s AS slot, %[3]s, count(), sum(Value)
		FROM otel_metrics_gauge
		WHERE %[4]s AND Attributes['%[5]s'] = '%[6]s'
		GROUP BY host, slot
		LIMIT %[7]d`,
		metricnames.ProbeAttrHost, probeSlotExpr(bucket), strings.Join(cols, ", "), where, metricnames.ProbeAttrPhase, metricnames.ProbePhaseTotal, probeRowLimit)
}

// Durations 见 ProbeCounter。耗时指标不带结果，没收到回应的那几次也在里面；扣的时候按桶夹到 0
func (r *probeRepository) Durations(ctx context.Context, since time.Duration, previous bool, bounds []float64, bucket time.Duration) (map[repository.ProbeSlot]repository.ProbeDurations, error) {
	window := since
	if previous && bucket <= 0 {
		window = 2 * since
	}
	where, args := probeWhere(metricnames.ProbeMetricDuration, "", window)
	if previous && bucket <= 0 {
		where += fmt.Sprintf(" AND TimeUnix < now() - INTERVAL %d SECOND", sqlpart.SinceSeconds(since))
	}
	return r.durations(ctx, where, args, bounds, bucket)
}

// DurationsInRange 见 ProbeSlotCounter
func (r *probeRepository) DurationsInRange(ctx context.Context, rng repository.ProbeRange, bounds []float64, bucket time.Duration) (map[repository.ProbeSlot]repository.ProbeDurations, error) {
	where, args := probeRangeWhere(metricnames.ProbeMetricDuration, "", rng)
	return r.durations(ctx, where, args, bounds, bucket)
}

func (r *probeRepository) durations(ctx context.Context, where string, whereArgs []any, bounds []float64, bucket time.Duration) (map[repository.ProbeSlot]repository.ProbeDurations, error) {
	if len(bounds) == 0 {
		return map[repository.ProbeSlot]repository.ProbeDurations{}, nil
	}
	skips := sqlpart.NewScanSkips("probeDurations")
	defer skips.Report()
	// 参数顺序与 SQL 里 ? 出现的顺序一致：先是 SELECT 里的各边界，再是 WHERE
	args := make([]any, 0, len(bounds)+len(whereArgs))
	for _, b := range bounds {
		args = append(args, b)
	}
	args = append(args, whereArgs...)
	rows, err := r.client.Query(ctx, buildProbeDurationsQuery(where, len(bounds), bucket), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe durations: %w", err)
	}
	defer rows.Close()
	out := map[repository.ProbeSlot]repository.ProbeDurations{}
	for rows.Next() {
		var slot repository.ProbeSlot
		cum := make([]uint64, len(bounds))
		var total uint64
		var sum float64
		dest := []any{&slot.Host, &slot.At}
		for i := range cum {
			dest = append(dest, &cum[i])
		}
		dest = append(dest, &total, &sum)
		if err := rows.Scan(dest...); err != nil {
			skips.Add(err)
			continue
		}
		if bucket <= 0 {
			slot.At = time.Time{}
		}
		out[slot] = repository.ProbeDurations{Bounds: bounds, Buckets: perBucket(cum, total), Sum: sum}
	}
	return out, rows.Err()
}

// perBucket 「边界以内的次数」（累计）→ 每桶的次数，最后一格是超出最后边界的
func perBucket(cum []uint64, total uint64) []int64 {
	out := make([]int64, len(cum)+1)
	var prev uint64
	for i, c := range cum {
		if c >= prev {
			out[i] = int64(c - prev)
		}
		prev = c
	}
	if total >= prev {
		out[len(cum)] = int64(total - prev)
	}
	return out
}
