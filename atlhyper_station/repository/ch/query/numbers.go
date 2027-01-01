package query

import "AtlHyper/model/apm"

// clamp 将值限制在 [min, max] 范围
func clamp(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// roundTo 四舍五入到指定小数位（NaN/Inf → 0）
func roundTo(v float64, decimals int) float64 { return apm.RoundTo(v, decimals) }

// roundRPS 对每秒次数智能舍入（apm.RoundRPS）
func roundRPS(v float64) float64 { return apm.RoundRPS(v) }
