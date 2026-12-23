// slo_ingress_history.go 一个入口服务按时间桶的请求数、错误与延迟。

package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/model_v3/slo"
)

// ──────────────────────────────────────────────────────────────
// GetSLOTimeSeries — 单个 ingress 服务的 SLO 时序
// ──────────────────────────────────────────────────────────────

// ──────────────────────────────────────────────────────────────
// GetSLOSummary — 仪表盘摘要
// ──────────────────────────────────────────────────────────────

// ──────────────────────────────────────────────────────────────
// GetIngressSLOHistory — Ingress SLO 时序数据
// ──────────────────────────────────────────────────────────────

// GetIngressSLOHistory 查询 Ingress SLO 时序数据
// since: 总时间范围, bucket: 每个桶的时间跨度
func (r *sloRepository) GetIngressSLOHistory(ctx context.Context, since, bucket time.Duration) ([]slo.SLOHistoryPoint, error) {
	skips := newScanSkips("GetIngressSLOHistory")
	defer skips.report()
	sec := sinceSeconds(since)
	bucketSec := sinceSeconds(bucket)

	// ── 请求计数时序：按 {ts, namespace, service, status_class} 分组 ──
	// 算法同 queryIngressSLO 的 Prometheus rate() 逻辑，但分区键加上桶 ts，
	// 每个 (ns, svc, class, bucket) 内独立做 counter-reset-safe 累加。
	countQuery := buildIngressHistoryQuery(
		fmt.Sprintf("AND TimeUnix >= now() - INTERVAL %d SECOND", sec), bucketSec)

	rows, err := r.client.Query(ctx, countQuery)
	if err != nil {
		return nil, fmt.Errorf("query ingress history counts: %w", err)
	}
	defer rows.Close()

	type bucketKey struct {
		ts  time.Time
		svc string
	}
	dataMap := make(map[bucketKey]*historyCounts)

	for rows.Next() {
		var ts time.Time
		var ns, svc, class string
		var delta float64
		if err := rows.Scan(&ts, &ns, &svc, &class, &delta); err != nil {
			skips.add(err)
			continue
		}
		svcKey := slo.ServiceKey(ns, svc)
		if svcKey == "" {
			continue
		}
		key := bucketKey{ts: ts, svc: svcKey}
		d, ok := dataMap[key]
		if !ok {
			d = &historyCounts{}
			dataMap[key] = d
		}
		d.add(class, int64(delta))
	}

	// ── 延迟时序：按 {svc, ts, code, method} 分组，计算 delta 桶 ──
	latencyQuery := fmt.Sprintf(`
		SELECT Attributes['%s'] AS ns,
		       Attributes['%s'] AS svc,
		       toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
		       argMax(ExplicitBounds, TimeUnix) AS bounds,
		       argMax(BucketCounts, TimeUnix) AS latest,
		       argMin(BucketCounts, TimeUnix) AS earliest,
		       argMax(Sum, TimeUnix) AS sumLatest,
		       argMin(Sum, TimeUnix) AS sumEarliest,
		       argMax(Count, TimeUnix) AS cntLatest,
		       argMin(Count, TimeUnix) AS cntEarliest
		FROM otel_metrics_histogram
		WHERE MetricName = '%s'
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY ns, svc, ts
		HAVING count() >= 2
		ORDER BY ns, svc, ts
	`, labelNamespace, labelService, bucketSec, metricIngressDurationBucket, sec)

	latencyByBucket := make(map[bucketKey]*svcHistogram)
	latRows, latErr := r.client.Query(ctx, latencyQuery)
	if latErr == nil && latRows != nil {
		defer latRows.Close()
		for latRows.Next() {
			var ns, svc string
			var ts time.Time
			var bounds []float64
			var latest, earliest []uint64
			var sumLatest, sumEarliest float64
			var cntLatest, cntEarliest uint64
			if err := latRows.Scan(&ns, &svc, &ts, &bounds, &latest, &earliest,
				&sumLatest, &sumEarliest, &cntLatest, &cntEarliest); err != nil {
				continue
			}
			svcKey := slo.ServiceKey(ns, svc)
			if svcKey == "" {
				continue
			}
			key := bucketKey{ts: ts, svc: svcKey}
			hist, ok := latencyByBucket[key]
			if !ok {
				hist = &svcHistogram{}
				latencyByBucket[key] = hist
			}
			addHistogramDelta(hist, bounds, latest, earliest, sumLatest, sumEarliest, cntLatest, cntEarliest)
		}
	}

	// ── 组装结果 ──
	var result []slo.SLOHistoryPoint
	for key, d := range dataMap {
		if d.total <= 0 {
			continue
		}
		point := d.point(key.ts, key.svc, bucketSec)
		if hist, ok := latencyByBucket[key]; ok {
			// 契约桶已是毫秒，不再 ×1000（同 histToLatency）；桶带上，扣探测后重算用
			_, _, p95, p99, buckets := histToLatency(hist)
			point.P95Ms, point.P99Ms, point.LatencyBuckets = p95, p99, buckets
		}
		result = append(result, point)
	}
	if result == nil {
		result = []slo.SLOHistoryPoint{}
	}
	return result, nil
}
