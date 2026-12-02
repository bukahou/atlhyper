package core

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/subject"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// containerAnomalyMetric 确定性路径里「容器出问题」那一类的指标名
const containerAnomalyMetric = "container_anomaly"

// detectorOn 没接开关时一律开着
func (e *engine) detectorOn(key model.DetectorKey) bool {
	return e.detectors == nil || e.detectors.Enabled(key)
}

// 关掉一项检测 = 不再因它开新事件；主体已有进行中事件的实体照常算（keep 返回 true），那起事件照常走到恢复或升级，
// 不因为开关被拨而「假恢复」。与探测、Agent 失联两项的语义一致

// quietBaselineAnomalies 「和平时比」关着时：基线照常学习，但这一路的结果不再算异常（keep 的实体除外）。
// 结果仍然留着（不是删掉）：风险计算与状态机照常每轮评估
func quietBaselineAnomalies(results []*aiops.AnomalyResult, keep func(entityKey string) bool) []*aiops.AnomalyResult {
	out := make([]*aiops.AnomalyResult, len(results))
	for i, r := range results {
		if !r.IsAnomaly || keep(r.EntityKey) {
			out[i] = r
			continue
		}
		quiet := *r // 复制：结果对象可能还被基线状态引用
		quiet.IsAnomaly = false
		quiet.Score = 0
		out[i] = &quiet
	}
	return out
}

// withoutContainerAnomalies 「容器出问题」关着时去掉这一类确定性异常（keep 的实体除外；其余确定性信号照常）
func withoutContainerAnomalies(results []*aiops.AnomalyResult, keep func(entityKey string) bool) []*aiops.AnomalyResult {
	out := results[:0:0]
	for _, r := range results {
		if r.MetricName != containerAnomalyMetric || keep(r.EntityKey) {
			out = append(out, r)
		}
	}
	return out
}

// openIncidentEntities 实体所属的主体此刻有没有进行中的事件（关掉检测时这些实体照常算）
func (e *engine) openIncidentEntities(clusterID string, snap *cluster.ClusterSnapshot) func(entityKey string) bool {
	if e.sm == nil {
		return func(string) bool { return false }
	}
	open := map[string]bool{}
	for _, en := range e.sm.ActiveIncidents(clusterID) {
		open[en.SubjectKey] = true
	}
	if len(open) == 0 {
		return func(string) bool { return false }
	}
	subjects := subject.ResolveSubjects(snap)
	return func(entityKey string) bool {
		if s, ok := subjects[entityKey]; ok {
			return open[s]
		}
		return open[entityKey]
	}
}
