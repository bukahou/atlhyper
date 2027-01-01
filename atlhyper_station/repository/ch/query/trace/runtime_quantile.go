package trace

import (
	"context"
	"fmt"
	"sort"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// maxRuntimeQuantileRows 按格算分位数的那条查询最多读多少行（每格 × 每个 Pod × 每条序列一行）
const maxRuntimeQuantileRows = 20000

// runtimeHistBucket 一格里一个 Pod 一条直方图序列的计数
type runtimeHistBucket struct {
	at  time.Time // 所在的格
	pod string
	key uint64 // 序列（同一组属性）
	runtimeHist
}

// histogramNames 映到这个统一名的底层直方图指标名
func histogramNames(unified string) []any {
	var sources []apm.RuntimeSource
	for _, s := range apm.RuntimeHistogramSources {
		if s.Unified == unified {
			sources = append(sources, s)
		}
	}
	return metricNames(sources)
}

// hasHistogram 整段时间的直方图里有没有映到这个统一名的序列
func hasHistogram(hists []runtimeHist, unified string) bool {
	for _, h := range hists {
		if src := sourceOf(apm.RuntimeHistogramSources, h.name, h.attrs); src != nil && src.Unified == unified {
			return true
		}
	}
	return false
}

// quantileSeries 一个统一名（直方图）每格的 P99；行数到了上限时截掉最早的，返回曲线从哪一格起
func (r *runtimeRepository) quantileSeries(ctx context.Context, unified, service string, scope apm.ServiceScope, step int, since time.Duration, start, end string) (apm.RuntimeSeries, *time.Time, error) {
	where, args := runtimeWhere(service, scope, histogramNames(unified), since, start, end)
	q := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS b, MetricName,
		       `+sqlpart.InstanceExpr()+` AS pod, %s AS sk, any(Attributes) AS attrs, any(AggregationTemporality) AS temp,
		       argMin(BucketCounts, TimeUnix) AS first, argMax(BucketCounts, TimeUnix) AS last,
		       sumForEach(BucketCounts) AS total, argMax(ExplicitBounds, TimeUnix) AS bounds
		FROM otel_metrics_histogram
		WHERE %s
		GROUP BY b, MetricName, pod, sk
		ORDER BY b DESC
		LIMIT %d`, step, sqlpart.RuntimeSeriesKey, where, maxRuntimeQuantileRows+1)
	rows, err := r.client.Query(ctx, q, args...)
	if err != nil {
		return apm.RuntimeSeries{}, nil, fmt.Errorf("查运行时直方图（按格）: %w", err)
	}
	defer rows.Close()
	var buckets []runtimeHistBucket
	for rows.Next() {
		var h runtimeHistBucket
		if err := rows.Scan(&h.at, &h.name, &h.pod, &h.key, &h.attrs, &h.temporality, &h.first, &h.last, &h.total, &h.bounds); err != nil {
			return apm.RuntimeSeries{}, nil, fmt.Errorf("读运行时直方图（按格）: %w", err)
		}
		buckets = append(buckets, h)
	}
	if err := rows.Err(); err != nil {
		return apm.RuntimeSeries{}, nil, err
	}
	buckets, truncated := trimTruncatedHistBuckets(buckets, maxRuntimeQuantileRows)
	ser := quantileSeriesOf(buckets, unified)
	if truncated && len(ser.Points) > 0 {
		from := ser.Points[0].At
		return ser, &from, nil
	}
	return ser, nil, nil
}

// trimTruncatedHistBuckets 行按格从新到旧；多于 limit 行时只留前 limit 行，被截在中间的那一格不全，整格去掉
func trimTruncatedHistBuckets(newestFirst []runtimeHistBucket, limit int) ([]runtimeHistBucket, bool) {
	if len(newestFirst) <= limit {
		return newestFirst, false
	}
	cut := newestFirst[limit].at
	kept := newestFirst[:limit]
	for len(kept) > 0 && kept[len(kept)-1].at.Equal(cut) {
		kept = kept[:len(kept)-1]
	}
	return kept, true
}

// quantileSeriesOf 每格的 P99（统一成毫秒）：每个 Pod 每条序列先算这一格新增的计数 —— 增量型取这一格的合计；
// 累计型取这一格最后一次减上一格最后一次，第一格取格内首尾之差，计数归零时取这一格的最后一次；
// 同一格里桶的划分相同的序列相加后取分位数；这一格一次都没有时不出点
func quantileSeriesOf(rows []runtimeHistBucket, unified string) apm.RuntimeSeries {
	out := apm.RuntimeSeries{Metric: unified, Points: []apm.RuntimeValue{}}
	type seriesID struct {
		name, pod string
		key       uint64
	}
	bySeries := map[seriesID][]runtimeHistBucket{}
	for _, h := range rows {
		if src := sourceOf(apm.RuntimeHistogramSources, h.name, h.attrs); src == nil || src.Unified != unified {
			continue
		}
		id := seriesID{h.name, h.pod, h.key}
		bySeries[id] = append(bySeries[id], h)
	}
	type merged struct {
		counts []uint64
		bounds []float64
		scale  float64
	}
	perBucket := map[time.Time]*merged{}
	for _, hs := range bySeries {
		sort.Slice(hs, func(i, j int) bool { return hs[i].at.Before(hs[j].at) })
		var prevLast []uint64
		for _, h := range hs {
			delta := bucketDelta(h.runtimeHist, prevLast)
			prevLast = h.last
			at := h.at.UTC()
			m := perBucket[at]
			if m == nil {
				src := sourceOf(apm.RuntimeHistogramSources, h.name, h.attrs)
				m = &merged{counts: make([]uint64, len(delta)), bounds: h.bounds, scale: src.Scale}
				perBucket[at] = m
			}
			if len(delta) != len(m.counts) {
				continue // 桶的划分不同的序列合不到一起：不猜
			}
			for i, c := range delta {
				m.counts[i] += c
			}
		}
	}
	for at, m := range perBucket {
		var n uint64
		for _, c := range m.counts {
			n += c
		}
		if n == 0 {
			continue
		}
		out.Points = append(out.Points, apm.RuntimeValue{At: at, Value: histogramQuantile(m.counts, m.bounds, 0.99) * m.scale})
	}
	sort.Slice(out.Points, func(i, j int) bool { return out.Points[i].At.Before(out.Points[j].At) })
	return out
}

// bucketDelta 一格里新增的计数：增量型取合计；累计型有上一格时取与上一格最后一次之差，没有时取格内首尾之差
func bucketDelta(h runtimeHist, prevLast []uint64) []uint64 {
	if h.temporality == temporalityDelta || prevLast == nil {
		return histogramDelta(h)
	}
	return histogramDelta(runtimeHist{temporality: h.temporality, first: prevLast, last: h.last})
}
