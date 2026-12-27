package query

import (
	"context"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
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
	bounds        []float64
	buckets       []uint64
	mixedBounds   bool // 各入口的桶边界不一样，相加没有意义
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
			sum.mixedBounds = sum.mixedBounds || s.mixedBounds
			sum.addBuckets(s.bounds, s.buckets)
		}
	}
	if sum.total <= 0 {
		return cluster.SLOSitePoint{}, false
	}
	p := cluster.SLOSitePoint{Timestamp: time.Unix(minute*60, 0).UTC(),
		RPS: roundRPS(float64(sum.total) / slo.IngressRecentWindow.Seconds()), ErrorRate: roundTo(float64(sum.errors)/float64(sum.total)*100, 2)}
	if len(sum.bounds) > 0 && !sum.mixedBounds {
		p95 := slo.HistogramPercentile(sum.bounds, sum.buckets, 0.95)
		p.P95Ms = &p95
	}
	return p, true
}

func (s *siteMinuteStats) addBuckets(bounds []float64, counts []uint64) {
	switch {
	case len(bounds) == 0:
	case s.bounds == nil:
		s.bounds, s.buckets = bounds, slices.Clone(counts)
	case !slices.Equal(s.bounds, bounds) || len(s.buckets) != len(counts):
		s.mixedBounds = true
	default:
		for i, n := range counts {
			s.buckets[i] += n
		}
	}
}

// readCounts 每分钟的请求数与 5xx（与 SLO 历史同一条查询，不分后端）
func (r *siteHistoryRepository) readCounts(ctx context.Context, from, to time.Time, at func(time.Time) *siteMinuteStats) error {
	rows, err := r.client.Query(ctx, buildIngressHistoryQuery(ingressSeriesTimeFilter, 60), from, to)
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
		if slo.ServiceKey(ns, svc) == "" {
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

// readBuckets 每分钟的延迟分布：每条累积计数器取每分钟最后一份，与它自己的前一份相减
func (r *siteHistoryRepository) readBuckets(ctx context.Context, from, to time.Time, at func(time.Time) *siteMinuteStats) error {
	rows, err := r.client.Query(ctx, buildSiteBucketQuery(), from, to)
	if err != nil {
		return fmt.Errorf("query site history buckets: %w", err)
	}
	defer rows.Close()
	previous := map[[3]string][]uint64{}
	for rows.Next() {
		var ts time.Time
		var inst, ns, svc string
		var bounds []float64
		var counts []uint64
		if err := rows.Scan(&ts, &inst, &ns, &svc, &bounds, &counts); err != nil {
			return fmt.Errorf("scan site history buckets: %w", err)
		}
		if slo.ServiceKey(ns, svc) == "" {
			continue
		}
		key := [3]string{inst, ns, svc}
		before, seen := previous[key]
		previous[key] = counts
		if !seen || len(before) != len(counts) {
			continue // 第一份只作底：里面是从很久以前累积下来的
		}
		added := make([]uint64, len(counts))
		var requests uint64
		for i, n := range counts {
			if n >= before[i] {
				added[i] = n - before[i]
			} else {
				added[i] = n // 计数器从 0 重新数起
			}
			requests += added[i]
		}
		if requests > 0 {
			at(ts).addBuckets(bounds, added)
		}
	}
	return rows.Err()
}

// buildSiteBucketQuery 每分钟、每条累积计数器最后一份延迟桶（按入口实例分开，见 labelInstance），按时间排好
func buildSiteBucketQuery() string {
	return fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL 60 SECOND) AS ts,
		       ResourceAttributes['%s'] AS inst,
		       Attributes['%s'] AS ns,
		       Attributes['%s'] AS svc,
		       argMax(ExplicitBounds, TimeUnix) AS bounds,
		       argMax(BucketCounts, TimeUnix) AS latest
		FROM otel_metrics_histogram
		WHERE MetricName = '%s'
		  %s
		GROUP BY ts, inst, ns, svc
		ORDER BY ts
	`, labelInstance, labelNamespace, labelService, metricIngressDurationBucket, ingressSeriesTimeFilter)
}
