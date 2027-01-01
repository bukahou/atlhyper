package sqlpart

import "AtlHyper/model/apm"

// Clamp 将值限制在 [min, max] 范围
func Clamp(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// RoundTo 四舍五入到指定小数位（NaN/Inf → 0）
func RoundTo(v float64, decimals int) float64 { return apm.RoundTo(v, decimals) }

// RoundRPS 对每秒次数智能舍入（apm.RoundRPS）
func RoundRPS(v float64) float64 { return apm.RoundRPS(v) }
