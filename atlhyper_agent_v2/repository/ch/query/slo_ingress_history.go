// slo_ingress_history.go 一个入口服务按时间桶的请求数、错误与延迟。

package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/model_v3/slo"
)

// GetIngressSLOHistory 查询 Ingress SLO 时序数据
// since: 总时间范围, bucket: 每个桶的时间跨度
func (r *sloRepository) GetIngressSLOHistory(ctx context.Context, since, bucket time.Duration) ([]slo.SLOHistoryPoint, error) {
	skips := newScanSkips("GetIngressSLOHistory")
	defer skips.report()
	bucketSec := sinceSeconds(bucket)
	filter := fmt.Sprintf("AND TimeUnix >= now() - INTERVAL %d SECOND", sinceSeconds(since))

	rows, err := r.client.Query(ctx, buildIngressHistoryQuery(filter, bucketSec))
	if err != nil {
		return nil, fmt.Errorf("query ingress history counts: %w", err)
	}
	defer rows.Close()

	type bucketKey struct {
		ts  time.Time
		svc string
	}
	keys := r.backendKeys(ctx)
	dataMap := make(map[bucketKey]*historyCounts)
	for rows.Next() {
		var ts time.Time
		var ns, svc, class string
		var delta float64
		if err := rows.Scan(&ts, &ns, &svc, &class, &delta); err != nil {
			skips.add(err)
			continue
		}
		svcKey, err := keys.of(ns, svc)
		if err != nil {
			return nil, err
		}
		if svcKey == "" {
			continue
		}
		key := bucketKey{ts: ts.UTC(), svc: svcKey}
		d, ok := dataMap[key]
		if !ok {
			d = &historyCounts{}
			dataMap[key] = d
		}
		d.add(class, int64(delta))
	}

	latencyByBucket := make(map[bucketKey]*svcHistogram)
	if err := readIngressHistograms(ctx, r.client, buildIngressLatencyQuery(filter, bucketSec), nil, func(d durationIncrement) error {
		svcKey, err := keys.of(d.ns, d.svc)
		if err != nil || svcKey == "" {
			return err
		}
		key := bucketKey{ts: d.at.UTC(), svc: svcKey}
		if latencyByBucket[key] == nil {
			latencyByBucket[key] = &svcHistogram{}
		}
		latencyByBucket[key].add(d)
		return nil
	}); err != nil {
		sloLog.Warn("查入口各段的耗时分布失败，这一次只有请求数", "err", err)
	}

	result := []slo.SLOHistoryPoint{}
	for key, d := range dataMap {
		if d.total <= 0 {
			continue
		}
		point := d.point(key.ts, key.svc, bucketSec)
		if hist, ok := latencyByBucket[key]; ok {
			// 桶带上，扣探测后重算用
			_, _, p95, p99, buckets := histToLatency(hist)
			point.P95Ms, point.P99Ms, point.LatencyBuckets = p95, p99, buckets
		}
		result = append(result, point)
	}
	return result, nil
}
