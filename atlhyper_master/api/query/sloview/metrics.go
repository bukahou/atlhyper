package sloview

import (
	"AtlHyper/atlhyper_master/shared/model"
	slomodel "AtlHyper/model_v3/slo"
)

// ingressToSLOMetrics 将 IngressSLO 转换为 SLOMetrics
// IngressSLO 的 SuccessRate/ErrorRate 已经是 0-100 百分比（ClickHouse 聚合结果）
func ingressToSLOMetrics(ing slomodel.IngressSLO) *model.SLOMetrics {
	estimated, floor := slomodel.P95Floor([]slomodel.IngressSLO{ing})
	return &model.SLOMetrics{
		P95Estimated:   estimated,
		P95Floor:       int(floor),
		Availability:   ing.SuccessRate,
		P95Latency:     int(ing.P95Ms),
		P99Latency:     int(ing.P99Ms),
		ErrorRate:      ing.ErrorRate,
		RequestsPerSec: ing.RPS,
		TotalRequests:  ing.TotalRequests,
		GoodRequests:   ing.TotalRequests - ing.TotalErrors,
		BadRequests:    ing.TotalErrors,
	}
}
