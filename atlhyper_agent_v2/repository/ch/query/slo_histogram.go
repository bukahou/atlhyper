// slo_histogram.go 直方图各行合成一个服务的桶，再算平均与分位。

package query

import "AtlHyper/model_v3/slo"

// ──────────────────────────────────────────────────────────────
// 共用辅助：从 ClickHouse histogram delta 行汇聚到 per-svc 桶
// ──────────────────────────────────────────────────────────────

// svcHistogram 聚合后的 per-service histogram (delta counts)
type svcHistogram struct {
	bounds []float64
	counts []uint64
	// sum / count 来自 histogram 的 Sum / Count 字段（窗口内 delta 累加）。
	// 桶只能给出分位数的近似（受固定桶宽限制），而 Sum/Count 相除是精确均值 ——
	// 两者用途不同，都要保留。
	sum   float64
	count uint64
}

// addHistogramDelta 把一行的 delta（桶计数 + Sum/Count）累加到 hist。
//
// 同一服务在窗口内可能有多个系列（不同 status_class），各自是独立累积计数器，
// 必须逐系列取 delta 再相加；直接用最新值会把窗口之前的历史总量算进来。
func addHistogramDelta(hist *svcHistogram, bounds []float64, latest, earliest []uint64,
	sumLatest, sumEarliest float64, cntLatest, cntEarliest uint64) {
	// 首次：初始化 bounds 和 counts
	if len(hist.bounds) == 0 {
		hist.bounds = bounds
		hist.counts = make([]uint64, len(latest))
	}
	for i := 0; i < len(latest) && i < len(hist.counts); i++ {
		if i < len(earliest) && latest[i] >= earliest[i] {
			hist.counts[i] += latest[i] - earliest[i]
		} else {
			hist.counts[i] += latest[i] // counter reset
		}
	}

	// Sum / Count 同样按 counter-reset-safe 方式取 delta
	if cntLatest >= cntEarliest {
		hist.count += cntLatest - cntEarliest
	} else {
		hist.count += cntLatest
	}
	if sumLatest >= sumEarliest {
		hist.sum += sumLatest - sumEarliest
	} else {
		hist.sum += sumLatest
	}
}

// histAvgMs 由 Sum/Count 求精确平均延迟（毫秒）。零请求时返回 0，不除零。
func histAvgMs(hist *svcHistogram) float64 {
	if hist == nil || hist.count == 0 {
		return 0
	}
	return roundTo(hist.sum/float64(hist.count), 2)
}

// histToLatency 从聚合后的 histogram 提取分位数和桶列表
func histToLatency(hist *svcHistogram) (p50, p90, p95, p99 float64, buckets []slo.LatencyBucket) {
	// 契约桶单位已是毫秒，直接取用 —— 不再 ×1000。
	// （Traefik 时代桶为秒，故旧实现有换算；换算残留会让 P99 放大一千倍，
	//   且不产生任何报错，只是数字离谱。见 TestHistToLatency_BucketsAreMilliseconds）
	p50 = roundTo(slo.HistogramPercentile(hist.bounds, hist.counts, 0.50), 2)
	p90 = roundTo(slo.HistogramPercentile(hist.bounds, hist.counts, 0.90), 2)
	p95 = roundTo(slo.HistogramPercentile(hist.bounds, hist.counts, 0.95), 2)
	p99 = roundTo(slo.HistogramPercentile(hist.bounds, hist.counts, 0.99), 2)

	for i, b := range hist.bounds {
		var cnt int64
		if i < len(hist.counts) {
			cnt = int64(hist.counts[i])
		}
		buckets = append(buckets, slo.LatencyBucket{
			LE:    roundTo(b, 2), // 契约单位毫秒
			Count: cnt,
		})
	}
	if len(hist.counts) > len(hist.bounds) && len(hist.bounds) > 0 {
		buckets = append(buckets, slo.LatencyBucket{
			LE:    roundTo(hist.bounds[len(hist.bounds)-1], 2), // 超出最后一个边界：没有上界
			Inf:   true,
			Count: int64(hist.counts[len(hist.bounds)]),
		})
	}
	return
}
