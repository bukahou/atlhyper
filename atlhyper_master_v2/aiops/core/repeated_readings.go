package core

import (
	"slices"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// repeatedServiceKeys 这一轮服务统计与上一次是同一批请求的服务实体（处理快照时标出的 Repeated）
func repeatedServiceKeys(otel *cluster.OTelSnapshot) map[string]bool {
	if otel == nil {
		return nil
	}
	var keys map[string]bool
	for _, row := range otel.APMServices {
		if !row.Repeated {
			continue
		}
		if keys == nil {
			keys = make(map[string]bool)
		}
		keys[aiops.EntityKey(row.Namespace, "service", row.Name)] = true
	}
	return keys
}

// freshRisks 只按这一轮新证据算的各实体风险：同一批请求再读到的服务统计（沿用上一次的判定）不算新证据，
// 拿掉之后重算一遍（传给依赖方的那一份一起拿掉）；同一服务的日志、运行时等其他来源照算。
// 这一轮的异常全是新证据时返回 nil（与全部风险相同）
func (e *engine) freshRisks(clusterID string, graph *aiops.DependencyGraph, results []*aiops.AnomalyResult, otel *cluster.OTelSnapshot) map[string]float64 {
	repeated := repeatedServiceKeys(otel)
	if len(repeated) == 0 {
		return nil
	}
	notNew := func(a *aiops.AnomalyResult) bool {
		return a.IsAnomaly && repeated[a.EntityKey] && aiops.IsAPMServiceMetric(a.MetricName)
	}
	if !slices.ContainsFunc(results, notNew) {
		return nil
	}
	return e.scorer.FreshFinalRisks(clusterID, graph, results, func(a *aiops.AnomalyResult) bool { return !notNew(a) })
}

// attachEvidence 给各主体挂上只按新证据算的风险（主体的风险取成员里最高的，与 AggregateBySubject 同一口径）；
// fresh 为 nil 时不挂：证据全部是新的
func attachEvidence(subjectRisks map[string]*aiops.SubjectRisk, subjects map[string]string, fresh map[string]float64) {
	if fresh == nil {
		return
	}
	bySubject := make(map[string]float64, len(subjectRisks))
	for entityKey, r := range fresh {
		subjectKey, ok := subjects[entityKey]
		if !ok {
			subjectKey = entityKey
		}
		bySubject[subjectKey] = max(bySubject[subjectKey], r)
	}
	for key, sr := range subjectRisks {
		if sr != nil {
			sr.Evidence = &aiops.SubjectEvidence{FreshRFinal: min(bySubject[key], sr.RFinal)}
		}
	}
}
