// atlhyper_master_v2/aiops/risk/cluster_risk.go
// ClusterRisk 聚合
package risk

import (
	"math"
	"sort"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// SLOContext SLO 上下文（从 SLO 仓库获取）
type SLOContext struct {
	MaxBurnRate float64
}

// Aggregate 聚合 ClusterRisk = w1 × 最高的 R_final × 100 + w2 × SLO 燃烧因子 × 100（默认权重下最高 80）
func Aggregate(
	clusterID string,
	entityRisks map[string]*aiops.EntityRisk,
	finalRisks map[string]float64,
	sloCtx *SLOContext,
	config *RiskConfig,
	now int64,
) *aiops.ClusterRisk {
	// 1. 找最大 R_final
	var maxRFinal float64
	for _, r := range finalRisks {
		if r > maxRFinal {
			maxRFinal = r
		}
	}

	// 2. SLO burn rate factor
	sloBurnFactor := 0.0
	if sloCtx != nil {
		switch {
		case sloCtx.MaxBurnRate >= 2.0:
			sloBurnFactor = 1.0
		case sloCtx.MaxBurnRate >= 1.0:
			sloBurnFactor = 0.5
		}
	}

	// 3. 聚合
	risk := config.ClusterWeightMax*maxRFinal*100 +
		config.ClusterWeightSLO*sloBurnFactor*100

	if risk > 100 {
		risk = 100
	}

	// 4. Top 5 实体
	topEntities := topN(entityRisks, 5)

	// 5. 异常计数（有局部风险的实体即为异常）
	anomalies := map[string]*aiops.EntityRisk{}
	for key := range finalRisks {
		if entityRisks[key] != nil && entityRisks[key].RLocal > 0 {
			anomalies[key] = entityRisks[key]
		}
	}

	return &aiops.ClusterRisk{
		ClusterID:     clusterID,
		Risk:          math.Round(risk*10) / 10,
		Level:         aiops.ClusterRiskLevel(risk),
		TopEntities:   topEntities,
		TotalEntities: len(entityRisks),
		AnomalyCount:  len(anomalies),
		Anomalies:     topN(anomalies, aiops.AnomaliesNamed),
		UpdatedAt:     now,
	}
}

// topN 返回 R_final 最高的 N 个实体
func topN(risks map[string]*aiops.EntityRisk, n int) []*aiops.EntityRisk {
	sorted := make([]*aiops.EntityRisk, 0, len(risks))
	for _, r := range risks {
		sorted = append(sorted, r)
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].RFinal != sorted[j].RFinal {
			return sorted[i].RFinal > sorted[j].RFinal
		}
		return sorted[i].EntityKey < sorted[j].EntityKey // 一样高时顺序也固定，免得每轮换着点名
	})
	if len(sorted) > n {
		sorted = sorted[:n]
	}
	return sorted
}
