// atlhyper_master_v2/aiops/risk/cluster_risk.go
// ClusterRisk 聚合
package risk

import (
	"sort"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// Aggregate 数出有异常信号的实体（自己有局部风险的；只是被传到风险的不算），点名风险最高的几个
func Aggregate(clusterID string, entityRisks map[string]*aiops.EntityRisk, finalRisks map[string]float64) *aiops.ClusterRisk {
	anomalies := map[string]*aiops.EntityRisk{}
	for key := range finalRisks {
		if entityRisks[key] != nil && entityRisks[key].RLocal > 0 {
			anomalies[key] = entityRisks[key]
		}
	}

	return &aiops.ClusterRisk{
		ClusterID:    clusterID,
		AnomalyCount: len(anomalies),
		Anomalies:    topN(anomalies, aiops.AnomaliesNamed),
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
