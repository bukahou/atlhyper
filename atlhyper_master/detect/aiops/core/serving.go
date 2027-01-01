// atlhyper_master_v2/aiops/core/serving.go
// 工作负载主体这一轮的副本数：严重度封顶按它判（aiops.SubjectRisk.Severity）
package core

import (
	"slices"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/aiops/stuckrollout"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// attachServing 给工作负载主体挂上这一轮真采到的副本数；这一类沿用上一轮或没采到、快照里没有这个对象的不挂（不封顶）
func attachServing(subjectRisks map[string]*aiops.SubjectRisk, snap *cluster.ClusterSnapshot) {
	for key, sr := range subjectRisks {
		if sr == nil {
			continue
		}
		sr.Serving = servingOf(key, snap)
	}
}

// servingOf 工作负载这一轮真采到的副本数，与坏的是不是只有没起来的新版本；别的主体、没采到为 nil
func servingOf(subjectKey string, snap *cluster.ClusterSnapshot) *aiops.WorkloadReplicas {
	replicas, ok := aiops.FreshWorkloadReplicas(subjectKey, snap)
	if !ok {
		return nil
	}
	if snap.OwnedPodsCollected("Deployment") {
		replicas.OldServing, replicas.NewVersionDown = stuckrollout.OldVersionServing(subjectKey, snap)
	}
	return &replicas
}

// markRequestsWorse 坏的只是新版本的工作负载：背后的服务这一轮请求在失败、变慢或少了的标上，不按「没影响到人」封顶
func (e *engine) markRequestsWorse(clusterID string, subjectRisks map[string]*aiops.SubjectRisk) {
	for key, sr := range subjectRisks {
		if sr == nil || sr.Serving == nil || !sr.Serving.OldServing {
			continue
		}
		sr.RequestsWorse = slices.ContainsFunc(e.behind.servicesOf(clusterID, key), func(service string) bool { return requestsWorse(subjectRisks[service]) })
	}
}

// requestsWorse 这个服务自己的请求比平时差（够开事件的程度）
func requestsWorse(service *aiops.SubjectRisk) bool {
	if service == nil || service.Lead == nil || service.RFinal < aiops.RiskCleared {
		return false
	}
	return slices.ContainsFunc(service.Lead.Signals, func(s aiops.RiskSignal) bool {
		switch incident.SignalOf(s.Metric) {
		case aiops.SignalAPMErrors, aiops.SignalAPMLatency, aiops.SignalRequestDrop, aiops.SignalRequestVolume:
			return true
		}
		return false
	})
}
