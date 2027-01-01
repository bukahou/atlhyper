package ingress

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/slo"
)

// IngressSeriesTimeFilter 按一段绝对时间取（参数：起、止）
const IngressSeriesTimeFilter = "AND TimeUnix >= ? AND TimeUnix < ?"

// IngressSeries 各入口（按后端服务）在 [from, to) 里按格的请求数、5xx / 4xx 个数与错误率（百分数）。
// 与快照里入口的错误率同一个算法（请求计数按实例做重置安全的增量），不扣探测；不算延迟
func (r *sloRepository) IngressSeries(ctx context.Context, from, to time.Time, step time.Duration) ([]slo.SLOHistoryPoint, error) {
	skips := sqlpart.NewScanSkips("IngressSeries")
	defer skips.Report()
	bucketSec := int64(step / time.Second)
	if bucketSec <= 0 {
		return nil, fmt.Errorf("ingress series: 格宽须为正")
	}
	rows, err := r.client.Query(ctx, buildIngressHistoryQuery(IngressSeriesTimeFilter, bucketSec), twice(from.UTC(), to.UTC())...)
	if err != nil {
		return nil, fmt.Errorf("query ingress series: %w", err)
	}
	defer rows.Close()
	type key struct {
		ts  time.Time
		svc string
	}
	keys := r.backendKeys(ctx)
	byKey := map[key]*historyCounts{}
	var order []key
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
			return nil, err
		}
		n := int64(delta)
		if svcKey == "" || n <= 0 {
			continue
		}
		k := key{ts.UTC(), svcKey}
		c := byKey[k]
		if c == nil {
			c = &historyCounts{}
			byKey[k] = c
			order = append(order, k)
		}
		c.add(class, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read ingress series: %w", err)
	}
	out := make([]slo.SLOHistoryPoint, 0, len(order))
	for _, k := range order {
		out = append(out, byKey[k].point(k.ts, k.svc, bucketSec))
	}
	return out, nil
}

// historyCounts 一格、一个后端的请求计数：总数、5xx（算错误）、4xx（调用方的问题，单独记）
type historyCounts struct{ total, errors, client int64 }

// add 记一行（某个状态码类别在这一格的增量）；不是正数的不记
func (c *historyCounts) add(class string, n int64) {
	if n <= 0 {
		return
	}
	c.total += n
	switch {
	case isErrorStatusClass(class):
		c.errors += n
	case isClientErrorStatusClass(class):
		c.client += n
	}
}

// point 这一格的历史点（请求数、5xx / 4xx 个数、可用性与错误率、每秒请求）；延迟由调用方另填
func (c historyCounts) point(ts time.Time, svc string, bucketSec int64) slo.SLOHistoryPoint {
	p := slo.SLOHistoryPoint{Timestamp: ts, ServiceKey: svc, TotalRequests: c.total, TotalErrors: c.errors, ClientErrors: c.client}
	if bucketSec > 0 {
		p.RPS = sqlpart.RoundRPS(float64(c.total) / float64(bucketSec))
	}
	if c.total > 0 {
		p.Availability = sqlpart.RoundTo(float64(c.total-c.errors)/float64(c.total)*100, 2)
		p.ErrorRate = sqlpart.RoundTo(float64(c.errors)/float64(c.total)*100, 2)
	}
	return p
}
