package ingress

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/cluster"
	"AtlHyper/model/slo"
)

type siteHistoryRepository struct {
	client sdk.ClickHouseClient
}

// NewSiteHistoryRepository 查全站入口最近一段的每分钟曲线
func NewSiteHistoryRepository(client sdk.ClickHouseClient) repository.SiteHistoryRepository {
	return &siteHistoryRepository{client: client}
}

// siteWindowMinutes 每个点看它之前这么多分钟：与快照里入口「现在」的读数同一段
const siteWindowMinutes = int64(slo.IngressRecentWindow / time.Minute)

// siteBaselineMinutes 再往前多读几分钟：增量要拿前一份累积计数作底
const siteBaselineMinutes = 2

// siteMinuteStats 一分钟里全站的增量
type siteMinuteStats struct {
	total, errors int64
	buckets       slo.Histogram
}

// SiteHistory 见 repository.SiteHistoryRepository
func (r *siteHistoryRepository) SiteHistory(ctx context.Context, now time.Time, minutes int) ([]cluster.SLOSitePoint, error) {
	last := now.UTC().Truncate(time.Minute)
	first := last.Add(-time.Duration(minutes-1) * time.Minute)
	from, to := first.Add(-time.Duration(siteWindowMinutes+siteBaselineMinutes)*time.Minute), last.Add(time.Minute)
	byMinute := map[int64]*siteMinuteStats{}
	at := func(ts time.Time) *siteMinuteStats {
		m := ts.Unix() / 60
		if byMinute[m] == nil {
			byMinute[m] = &siteMinuteStats{}
		}
		return byMinute[m]
	}
	if err := r.readCounts(ctx, from, to, at); err != nil {
		return nil, err
	}
	if err := r.readBuckets(ctx, from, to, at); err != nil {
		return nil, err
	}
	points := make([]cluster.SLOSitePoint, 0, minutes)
	for m := first.Unix() / 60; m <= last.Unix()/60; m++ {
		if p, ok := sitePointAt(byMinute, m); ok {
			points = append(points, p)
		}
	}
	return points, nil
}

// sitePointAt 一个点：到这一分钟为止的 siteWindowMinutes 分钟合起来；这段时间没有请求时没有点（与快照一样）
func sitePointAt(byMinute map[int64]*siteMinuteStats, minute int64) (cluster.SLOSitePoint, bool) {
	var sum siteMinuteStats
	for m := minute - siteWindowMinutes + 1; m <= minute; m++ {
		if s := byMinute[m]; s != nil {
			sum.total, sum.errors = sum.total+s.total, sum.errors+s.errors
			sum.buckets.Append(s.buckets)
		}
	}
	if sum.total <= 0 {
		return cluster.SLOSitePoint{}, false
	}
	p := cluster.SLOSitePoint{Timestamp: time.Unix(minute*60, 0).UTC(),
		RPS: sqlpart.RoundRPS(float64(sum.total) / slo.IngressRecentWindow.Seconds()), ErrorRate: sqlpart.RoundTo(float64(sum.errors)/float64(sum.total)*100, 2)}
	if bounds, counts := sum.buckets.Merged(); len(bounds) > 0 {
		p95 := slo.HistogramPercentile(bounds, counts, 0.95)
		p.P95Ms = &p95
	}
	return p, true
}

// readCounts 每分钟的请求数与 5xx（与 SLO 历史同一条查询，不分后端）
func (r *siteHistoryRepository) readCounts(ctx context.Context, from, to time.Time, at func(time.Time) *siteMinuteStats) error {
	rows, err := r.client.Query(ctx, buildIngressHistoryQuery(IngressSeriesTimeFilter, 60), twice(from, to)...)
	if err != nil {
		return fmt.Errorf("query site history counts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ts time.Time
		var ns, svc, class string
		var delta float64
		if err := rows.Scan(&ts, &ns, &svc, &class, &delta); err != nil {
			return fmt.Errorf("scan site history counts: %w", err)
		}
		if svc == "" {
			continue
		}
		s := at(ts)
		s.total += int64(delta)
		if isErrorStatusClass(class) {
			s.errors += int64(delta)
		}
	}
	return rows.Err()
}

// readBuckets 每分钟的延迟分布
func (r *siteHistoryRepository) readBuckets(ctx context.Context, from, to time.Time, at func(time.Time) *siteMinuteStats) error {
	return readIngressHistograms(ctx, r.client, buildIngressLatencyQuery(IngressSeriesTimeFilter, 60), twice(from, to), func(d durationIncrement) error {
		if d.svc != "" {
			at(d.at).buckets.Add(d.bounds, d.counts)
		}
		return nil
	})
}
