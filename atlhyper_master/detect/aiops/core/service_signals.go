package core

import (
	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// routeServiceSignals 服务的两类确定性信号（错误率、P99 过门槛）按建图时同一个对应（correlator.ServiceTargets）换到目标实体上：
// 换成一份新的放回原位（不改原来那条），EntityKey 是目标、SourceKey 是原来的服务键（判同一批请求、低流量按它读那一行）。
// 返回换了几条
func routeServiceSignals(targets correlator.ServiceTargets, signals []*aiops.AnomalyResult) int {
	if len(targets) == 0 {
		return 0
	}
	n := 0
	for i, a := range signals {
		if a.MetricName != aiops.MetricAPMHighErrorRate && a.MetricName != aiops.MetricAPMHighP99Latency {
			continue
		}
		dst := targets.TargetOf(a.EntityKey)
		if dst == a.EntityKey {
			continue
		}
		routed := *a
		routed.EntityKey, routed.SourceKey = dst, a.EntityKey
		signals[i] = &routed
		n++
	}
	return n
}

// keepOwnServiceKeys 建图时哪些服务键这一轮不换实体：自己的键上还有没结束的事件（警告、事件中、恢复观察）的，
// 那起事件照旧在原来的键上走完（事件号不换、不在目标上另开一起），结束后再换。没有状态机时都可以换
func (e *engine) keepOwnServiceKeys(clusterID string) func(string) bool {
	if e.sm == nil {
		return nil
	}
	return func(serviceKey string) bool { return e.sm.OpenIncidentOf(clusterID, serviceKey) != "" }
}
