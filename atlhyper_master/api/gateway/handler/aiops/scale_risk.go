// atlhyper_master_v2/gateway/handler/aiops/scale_risk.go
//
// 风险分数单位约定（项目全局）:
//   - AIOps 核心层 (detect/aiops/risk/): [0, 1] 浮点概率（算法友好）
//   - Gateway / API 层:           [0, 100] 整数（前端友好，已 Scale）
//   - 前端:                       按 [0, 100] 显示，不再换算
//
// 本文件负责事件的边界转换：暴露给前端的事件列表与详情都必须经过这里。
package aiops

import (
	"math"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// toPercent 将 [0,1] 转换为 [0,100] 整数
func toPercent(v float64) float64 {
	return math.Round(v * 100)
}

// ScaleIncidents 转换事件列表里的峰值风险
func ScaleIncidents(src []*aiops.Incident) []*aiops.Incident {
	if src == nil {
		return nil
	}
	result := make([]*aiops.Incident, len(src))
	for i, inc := range src {
		if inc == nil {
			continue
		}
		cp := *inc
		cp.PeakRiskLevel = aiops.RiskLevel(inc.PeakRisk) // 分档按 0–1 的原值
		cp.PeakRisk = toPercent(cp.PeakRisk)
		cp.RiskBasis = aiops.RiskBasisOf(inc.Source)
		result[i] = &cp
	}
	return result
}

// ScaleIncidentDetail 转换事件详情中的实体分数
func ScaleIncidentDetail(src *aiops.IncidentDetail) *aiops.IncidentDetail {
	if src == nil {
		return nil
	}
	cp := *src
	cp.PeakRiskLevel = aiops.RiskLevel(src.PeakRisk) // 分档按 0–1 的原值
	cp.PeakRisk = toPercent(cp.PeakRisk)
	cp.RiskBasis = aiops.RiskBasisOf(src.Source)
	if src.Entities != nil {
		cp.Entities = make([]*aiops.IncidentEntity, len(src.Entities))
		for i, e := range src.Entities {
			eCp := *e
			eCp.RLocal = toPercent(eCp.RLocal)
			eCp.RFinal = toPercent(eCp.RFinal)
			cp.Entities[i] = &eCp
		}
	}
	return &cp
}
