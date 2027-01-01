// slo_ingress_history.go 一个入口服务按时间桶的请求数、错误与延迟。

package ingress

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/slo"
)

// GetIngressSLOHistory 查询 Ingress SLO 时序数据
// since: 总时间范围, bucket: 每个桶的时间跨度
func (r *sloRepository) GetIngressSLOHistory(ctx context.Context, since, bucket time.Duration) ([]slo.SLOHistoryPoint, error) {
	filter := fmt.Sprintf("AND TimeUnix >= now() - INTERVAL %d SECOND", sqlpart.SinceSeconds(since))
	points, latencyErr, err := r.ingressHistory(ctx, filter, nil, sqlpart.SinceSeconds(bucket))
	if latencyErr != nil {
		sloLog.Warn("查入口各段的耗时分布失败，这一次只有请求数", "err", latencyErr)
	}
	return points, err
}

// IngressHistory 各后端按格的请求数、错误与延迟桶，时间条件由调用方给（见 sloRepository.ingressHistory）
type IngressHistory func(ctx context.Context, filter string, args []any, bucketSec int64) (points []slo.SLOHistoryPoint, latencyErr, err error)

// IngressHistoryOf 给按整点小时存历史的用：与 GetIngressSLOHistory 同一个算法
func IngressHistoryOf(client sdk.ClickHouseClient, backends repository.BackendNameSource) IngressHistory {
	return (&sloRepository{client: client, backends: backends}).ingressHistory
}

// ingressHistory 各后端按格的请求数、错误与延迟桶；filter 是时间条件，args 是它的参数（给一遍）。
// latencyErr 是只有耗时分布没查到：各点照样给，P95 / P99 与桶为空
func (r *sloRepository) ingressHistory(ctx context.Context, filter string, args []any, bucketSec int64) (points []slo.SLOHistoryPoint, latencyErr, err error) {
	skips := sqlpart.NewScanSkips("GetIngressSLOHistory")
	defer skips.Report()
	args = twice(args...)
	rows, err := r.client.Query(ctx, buildIngressHistoryQuery(filter, bucketSec), args...)
	if err != nil {
		return nil, nil, fmt.Errorf("query ingress history counts: %w", err)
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
			skips.Add(err)
			continue
		}
		svcKey, err := keys.of(ns, svc)
		if err != nil {
			return nil, nil, err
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
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("read ingress history counts: %w", err)
	}

	latencyByBucket := make(map[bucketKey]*svcHistogram)
	latencyErr = readIngressHistograms(ctx, r.client, buildIngressLatencyQuery(filter, bucketSec), args, func(d durationIncrement) error {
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
	})

	result := []slo.SLOHistoryPoint{}
	for key, d := range dataMap {
		if d.total <= 0 {
			continue
		}
		point := d.point(key.ts, key.svc, bucketSec)
		if hist, ok := latencyByBucket[key]; ok {
			// 桶带上，扣探测后重算用
			p95, p99, buckets := histToLatency(hist)
			point.P95Ms, point.P99Ms, point.LatencyBuckets = p95, p99, buckets
		}
		result = append(result, point)
	}
	return result, latencyErr, nil
}
