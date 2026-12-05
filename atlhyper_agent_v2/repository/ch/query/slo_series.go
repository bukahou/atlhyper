package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/model_v3/slo"
)

// ingressSeriesTimeFilter 按一段绝对时间取（参数：起、止）
const ingressSeriesTimeFilter = "AND TimeUnix >= ? AND TimeUnix < ?"

// IngressSeries 各入口（按后端服务）在 [from, to) 里按格的请求数与错误率（百分数）。
// 与快照里入口的错误率同一个算法（请求计数按实例做重置安全的增量），不扣探测；不算延迟
func (r *sloRepository) IngressSeries(ctx context.Context, from, to time.Time, step time.Duration) ([]slo.SLOHistoryPoint, error) {
	skips := newScanSkips("IngressSeries")
	defer skips.report()
	bucketSec := int64(step / time.Second)
	if bucketSec <= 0 {
		return nil, fmt.Errorf("ingress series: 格宽须为正")
	}
	rows, err := r.client.Query(ctx, buildIngressHistoryQuery(ingressSeriesTimeFilter, bucketSec), from.UTC(), to.UTC())
	if err != nil {
		return nil, fmt.Errorf("query ingress series: %w", err)
	}
	defer rows.Close()
	type key struct {
		ts  time.Time
		svc string
	}
	type counts struct{ total, errors int64 }
	byKey := map[key]*counts{}
	var order []key
	for rows.Next() {
		var ts time.Time
		var ns, svc, class string
		var delta float64
		if err := rows.Scan(&ts, &ns, &svc, &class, &delta); err != nil {
			skips.add(err)
			continue
		}
		svcKey := slo.ServiceKey(ns, svc)
		n := int64(delta)
		if svcKey == "" || n <= 0 {
			continue
		}
		k := key{ts.UTC(), svcKey}
		c := byKey[k]
		if c == nil {
			c = &counts{}
			byKey[k] = c
			order = append(order, k)
		}
		c.total += n
		if isErrorStatusClass(class) {
			c.errors += n
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read ingress series: %w", err)
	}
	out := make([]slo.SLOHistoryPoint, 0, len(order))
	for _, k := range order {
		c := byKey[k]
		out = append(out, slo.SLOHistoryPoint{
			Timestamp: k.ts, ServiceKey: k.svc, TotalRequests: c.total, RPS: roundRPS(float64(c.total) / float64(bucketSec)),
			Availability: roundTo(float64(c.total-c.errors)/float64(c.total)*100, 2), ErrorRate: roundTo(float64(c.errors)/float64(c.total)*100, 2),
		})
	}
	return out, nil
}
