// slo_context.go 风险评分用的 SLO 情况：错误预算的消耗速度。

package core

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops/risk"
	"AtlHyper/atlhyper_master_v2/database"
	slocalc "AtlHyper/atlhyper_master_v2/slo"
	"AtlHyper/model_v3/slo"
)

// ==================== 内部方法 ====================

// buildSLOContext 从 OTelSnapshot 构建 SLO 上下文
func (e *engine) buildSLOContext(clusterID string) *risk.SLOContext {
	if e.sloRepo == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(e.bgCtx, 5*time.Second)
	defer cancel()

	// 获取集群所有 SLO 目标
	targets, err := e.sloRepo.GetTargets(ctx, clusterID)
	if err != nil || len(targets) == 0 {
		return nil
	}

	// 获取最新 OTelSnapshot 中的 Ingress 数据
	timeline, _ := e.store.GetOTelTimeline(clusterID, time.Now().Add(-30*time.Second))
	if len(timeline) == 0 || timeline[len(timeline)-1].Snapshot == nil {
		return nil
	}
	otel := timeline[len(timeline)-1].Snapshot
	if len(otel.SLOIngress) == 0 {
		return nil
	}

	burn, hasData := maxBurnRate(targets, otel.SLOIngress)
	if !hasData {
		return nil
	}

	return &risk.SLOContext{
		MaxBurnRate: burn,
	}
}

// maxBurnRate 各 SLO 目标的错误预算燃烧率取最大值（没有任何目标对得上入口数据时 ok=false）。
// 目标按「域名」登记，入口按 IngressSLO.MatchesHost 找（与 SLO 页面同一规则）；
// 燃烧率按入口的请求数与错误数精确算（slo.BurnRateOfCounts），不用 Agent 四舍五入过的错误率
func maxBurnRate(targets []*database.SLOTarget, ingresses []slo.IngressSLO) (float64, bool) {
	var maxRate float64
	hasData := false
	for _, t := range targets {
		for i := range ingresses {
			if !ingresses[i].MatchesHost(t.Host) {
				continue
			}
			if burn := slocalc.BurnRateOfCounts(ingresses[i].TotalRequests, ingresses[i].TotalErrors, t.AvailabilityTarget); burn > maxRate {
				maxRate = burn
			}
			hasData = true
		}
	}
	return maxRate, hasData
}
