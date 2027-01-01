// 风险评分权重配置
package risk

import "AtlHyper/atlhyper_master/shared/aiops"

// RiskConfig 风险评分配置
type RiskConfig struct {
	// Stage 1: 局部风险 (按实体类型 → 指标名 → 权重与通道)
	MetricConfigs map[string]map[string]aiops.MetricWeight

	// Stage 2: 时序参数
	// TemporalTimeConstant τ（秒），时序权重指数增长的时间常数（持续 τ 秒增长到 1 − 1/e，不是半衰期），默认 300（5 分钟）
	TemporalTimeConstant float64

	// Stage 3: 传播参数
	SelfWeight float64 // α，默认 0.6 (自身 60%，传播 40%)
}

// DefaultRiskConfig 返回默认配置
func DefaultRiskConfig() *RiskConfig {
	return &RiskConfig{
		MetricConfigs:        aiops.MetricWeights(),
		TemporalTimeConstant: 300,
		SelfWeight:           0.6,
	}
}

// GetMetricConfigs 获取指定实体类型的指标配置
func (c *RiskConfig) GetMetricConfigs(entityType string) map[string]aiops.MetricWeight {
	if m, ok := c.MetricConfigs[entityType]; ok {
		return m
	}
	return map[string]aiops.MetricWeight{}
}
