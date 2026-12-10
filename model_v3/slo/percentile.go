package slo

// HistogramPercentile 从 Prometheus-style histogram 计算百分位数（Agent 各处与全站分位共用）
//
// bounds: 桶边界 (ExplicitBounds)，升序排列
// counts: 每个桶的计数 (BucketCounts)，len(counts) == len(bounds) + 1
// p: 百分位数 (0.0 - 1.0)
//
// 使用线性插值估算百分位值。最后一个桶（+Inf）使用最后一个边界值。
func HistogramPercentile(bounds []float64, counts []uint64, p float64) float64 {
	if len(bounds) == 0 || len(counts) == 0 {
		return 0
	}
	if p <= 0 {
		return 0
	}
	if p >= 1 {
		if len(bounds) > 0 {
			return bounds[len(bounds)-1]
		}
		return 0
	}

	// 计算总数
	var total uint64
	for _, c := range counts {
		total += c
	}
	if total == 0 {
		return 0
	}

	target := float64(total) * p

	// 累积计数找到目标桶
	var cumulative uint64
	for i, c := range counts {
		cumulative += c
		if float64(cumulative) >= target {
			// 在第 i 个桶中找到了
			var lower, upper float64
			var prevCumulative uint64

			if i == 0 {
				lower = 0
			} else {
				lower = bounds[i-1]
				prevCumulative = cumulative - c
			}

			if i < len(bounds) {
				upper = bounds[i]
			} else {
				// +Inf 桶，使用最后一个边界
				if len(bounds) > 0 {
					return bounds[len(bounds)-1]
				}
				return 0
			}

			// 线性插值
			if c == 0 {
				return lower
			}
			fraction := (target - float64(prevCumulative)) / float64(c)
			return lower + fraction*(upper-lower)
		}
	}

	// 不应到达这里
	if len(bounds) > 0 {
		return bounds[len(bounds)-1]
	}
	return 0
}
