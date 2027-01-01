package apm

import "math"

// RoundTo 四舍五入到指定小数位（NaN/Inf → 0）
func RoundTo(v float64, decimals int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	pow := math.Pow(10, float64(decimals))
	return math.Round(v*pow) / pow
}

// RoundRPS 对每秒次数智能舍入
//
// 大窗口（如 1d/7d/30d）下它可能非常小（如 373/86400 = 0.004），固定 2 位小数会丢失为 0。至少保留 2 位有效数字：
//
//	1.234  → 1.23  (2 位小数足够)
//	0.123  → 0.12
//	0.0043 → 0.0043 (自动扩展到 4 位)
func RoundRPS(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	digits := 2
	if v < 1 {
		digits = min(2-int(math.Floor(math.Log10(v))), 6)
	}
	pow := math.Pow(10, float64(digits))
	return math.Round(v*pow) / pow
}
