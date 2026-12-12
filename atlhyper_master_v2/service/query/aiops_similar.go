package query

import "slices"

// durationSpread 几起事件持续时长的中位数与最长：一起很长的不会把「一般持续多久」拉高（平均会）。
// 少于 2 起时中位数为 nil（只有一起时没有「一般」可言）；偶数起取中间两起的平均
func durationSpread(durations []int64) (median *int64, longest int64) {
	if len(durations) == 0 {
		return nil, 0
	}
	sorted := slices.Clone(durations)
	slices.Sort(sorted)
	longest = sorted[len(sorted)-1]
	if len(sorted) < 2 {
		return nil, longest
	}
	mid := len(sorted) / 2
	m := sorted[mid]
	if len(sorted)%2 == 0 {
		m = (sorted[mid-1] + sorted[mid]) / 2
	}
	return &m, longest
}
