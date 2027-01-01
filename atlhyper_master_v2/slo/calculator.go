// atlhyper_master_v2/slo/calculator.go
// SLO 核心算法模块
package slo

import (
	model_v3 "AtlHyper/model_v3"
)

// CalculateAvailability 计算可用性
// 返回值：百分比（如 99.95 表示 99.95%）
func CalculateAvailability(totalRequests, errorRequests int64) float64 {
	if totalRequests == 0 {
		return 100.0 // 无请求时视为 100% 可用
	}
	successRequests := totalRequests - errorRequests
	if successRequests < 0 {
		successRequests = 0
	}
	return float64(successRequests) / float64(totalRequests) * 100
}

// CalculateErrorRate 计算错误率
// 返回值：百分比（如 0.05 表示 0.05%）
func CalculateErrorRate(totalRequests, errorRequests int64) float64 {
	if totalRequests == 0 {
		return 0
	}
	return float64(errorRequests) / float64(totalRequests) * 100
}

// AvailabilityBelow 可用性没达到目标：错误次数超过目标允许的次数（allowedBadEvents，按目标的十进制写法精确算）。
// 按次数判，不按四舍五入过的成功率（20,000,000 次错 20,001 次显示成 99.9% 也是没达标）；没有请求时不算没达标
func AvailabilityBelow(totalRequests, badRequests int64, targetAvailability float64) bool {
	return totalRequests > 0 && badRequests > allowedBadEvents(totalRequests, targetAvailability)
}

// DetermineStatus 判断 SLO 状态（可用性按次数判，见 AvailabilityBelow）
// 返回值：healthy / warning / critical
func DetermineStatus(totalRequests, badRequests int64, targetAvail float64, actualP95, targetP95 int) string {
	// 可用性未达标 -> critical
	if AvailabilityBelow(totalRequests, badRequests, targetAvail) {
		return string(model_v3.HealthStatusCritical)
	}
	// 延迟超标 -> warning
	if actualP95 > targetP95 {
		return string(model_v3.HealthStatusWarning)
	}
	return string(model_v3.HealthStatusHealthy)
}
