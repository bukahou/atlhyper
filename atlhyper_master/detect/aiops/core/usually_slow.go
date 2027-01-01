package core

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// unlikeUsual 过了固定的线（P99 五秒、集群错误日志五百条）的里头，去掉平时就这样的
func (e *engine) unlikeUsual(clusterID string, over []*aiops.AnomalyResult) []*aiops.AnomalyResult {
	now := e.clockNow()
	return slices.DeleteFunc(over, func(a *aiops.AnomalyResult) bool {
		switch a.MetricName {
		case aiops.MetricAPMHighP99Latency:
			return e.sustained.UsuallySlow(clusterID, a.ReadingKey(), a.EntityKey, a.CurrentValue, now)
		case aiops.MetricLogErrorSpike:
			return e.sustained.UsuallyLogging(clusterID, a.CurrentValue, now)
		}
		return false
	})
}
