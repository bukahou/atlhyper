package core

import (
	"slices"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// unlikeUsualFailures 服务的失败比例过了线、可是按它平时的失败比例碰巧也凑得出来的，不算异常
func (e *engine) unlikeUsualFailures(clusterID string, otel *cluster.OTelSnapshot, results []*aiops.AnomalyResult, targets correlator.ServiceTargets) []*aiops.AnomalyResult {
	if otel == nil || e.sustained == nil {
		return results
	}
	now := e.clockNow()
	for i, r := range results {
		if !r.IsAnomaly || !aiops.IsServiceErrorMetric(r.MetricName) {
			continue
		}
		at := slices.IndexFunc(otel.APMServices, func(s apm.APMService) bool {
			return aiops.ServiceKey(s.Namespace, s.Name, s.Environment) == r.ReadingKey()
		})
		if at < 0 || !e.sustained.UsuallyFailing(clusterID, r.ReadingKey(), targets.TargetOf(r.ReadingKey()), otel.APMServices[at].SpanCount, otel.APMServices[at].ErrorCount, now) {
			continue
		}
		quiet := *r // 复制：结果对象可能还被基线状态引用
		quiet.IsAnomaly, quiet.AbsoluteBreach, quiet.Score = false, false, 0
		results[i] = &quiet
	}
	return results
}
