// slo_histogram.go 入口的耗时分布：累积计数相减成每一格的增量，再合成一个服务的桶、平均与分位。

package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/slo"
)

// svcHistogram 一个后端合起来的分布（增量）
type svcHistogram struct {
	buckets slo.Histogram
	// 合计与次数。桶只能给出分位数的近似（受固定桶宽限制），这两个相除是精确均值，两者用途不同，都要保留
	sum   float64
	count uint64
}

func (h *svcHistogram) add(d durationIncrement) {
	h.buckets.Add(d.bounds, d.counts)
	h.sum += d.sum
	h.count += d.count
}

// durationIncrement 一条累积计数器在一格里的增量
type durationIncrement struct {
	at      time.Time // 格的开头
	ns, svc string
	bounds  []float64
	counts  []uint64
	sum     float64
	count   uint64
}

// histogramSnapshot 某一刻的累积计数
type histogramSnapshot struct {
	counts []uint64
	sum    float64
	count  uint64
}

// since 从 before 到这一份的增量。计数器从零重新数起时（比原来的小）取这一份本身：几样各自判，桶也逐个判
func (s histogramSnapshot) since(before histogramSnapshot) histogramSnapshot {
	out := histogramSnapshot{counts: make([]uint64, len(s.counts)), sum: s.sum, count: s.count}
	for i, n := range s.counts {
		out.counts[i] = n
		if i < len(before.counts) && n >= before.counts[i] {
			out.counts[i] = n - before.counts[i]
		}
	}
	if s.count >= before.count {
		out.count = s.count - before.count
	}
	if s.sum >= before.sum {
		out.sum = s.sum - before.sum
	}
	return out
}

func (s histogramSnapshot) plus(more histogramSnapshot) histogramSnapshot {
	for i, n := range more.counts {
		if i < len(s.counts) {
			s.counts[i] += n
		}
	}
	s.sum, s.count = s.sum+more.sum, s.count+more.count
	return s
}

// readIngressHistograms 逐格交出各条计数器的增量（没有增量的不交）。底是同一条计数器上一格最晚的那一份；
// 第一格没有上一份，用格里最早的那一份，从零数起的（见 bornLater）用零
func readIngressHistograms(ctx context.Context, client sdk.ClickHouseClient, query string, args []any, emit func(durationIncrement) error) error {
	rows, err := client.Query(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("query ingress durations: %w", err)
	}
	defer rows.Close()
	type series struct{ inst, ns, svc, port, route, bounds string }
	previous := map[series]histogramSnapshot{}
	for rows.Next() {
		var key series
		var d durationIncrement
		var latest, earliest, peak histogramSnapshot
		var born uint8
		if err := rows.Scan(&d.at, &key.inst, &key.ns, &key.svc, &key.port, &key.route, &d.bounds, &latest.counts, &earliest.counts, &peak.counts,
			&latest.sum, &earliest.sum, &peak.sum, &latest.count, &earliest.count, &peak.count, &born); err != nil {
			return fmt.Errorf("scan ingress durations: %w", err)
		}
		key.bounds = fmt.Sprint(d.bounds)
		before, seen := previous[key]
		if !seen && born == 0 {
			before = earliest
		}
		previous[key] = latest
		added := latest.since(before)
		if latest.count < peak.count { // 这一格里重新数起过：重启之前的加上之后的
			added = peak.since(before).plus(latest)
		}
		if added.count == 0 {
			continue
		}
		d.ns, d.svc, d.counts, d.sum, d.count = key.ns, key.svc, added.counts, added.sum, added.count
		if err := emit(d); err != nil {
			return err
		}
	}
	return rows.Err()
}

// histAvgMs 由 Sum/Count 求精确平均延迟（毫秒）。零请求时返回 0，不除零。
func histAvgMs(hist *svcHistogram) float64 {
	if hist == nil || hist.count == 0 {
		return 0
	}
	return roundTo(hist.sum/float64(hist.count), 2)
}

// histToLatency 从合起来的分布取分位数和桶列表。桶的边界已经是毫秒，直接取用，⛔ 不再 ×1000
func histToLatency(hist *svcHistogram) (p50, p90, p95, p99 float64, buckets []slo.LatencyBucket) {
	bounds, counts := hist.buckets.Merged()
	p50 = roundTo(slo.HistogramPercentile(bounds, counts, 0.50), 2)
	p90 = roundTo(slo.HistogramPercentile(bounds, counts, 0.90), 2)
	p95 = roundTo(slo.HistogramPercentile(bounds, counts, 0.95), 2)
	p99 = roundTo(slo.HistogramPercentile(bounds, counts, 0.99), 2)

	for i, b := range bounds {
		var cnt int64
		if i < len(counts) {
			cnt = int64(counts[i])
		}
		buckets = append(buckets, slo.LatencyBucket{LE: roundTo(b, 2), Count: cnt})
	}
	if len(counts) > len(bounds) && len(bounds) > 0 {
		buckets = append(buckets, slo.LatencyBucket{
			LE:    roundTo(bounds[len(bounds)-1], 2), // 超出最后一个边界：没有上界
			Inf:   true,
			Count: int64(counts[len(bounds)]),
		})
	}
	return
}
