package core

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// containerAnomalyMetric 确定性路径里「容器出问题」那一类的指标名
const containerAnomalyMetric = "container_anomaly"

// detectorOn 没接开关时一律开着
func (e *engine) detectorOn(key model.DetectorKey) bool {
	return e.detectors == nil || e.detectors.Enabled(key)
}

// quietBaselineAnomalies 「和平时比」关着时：基线照常学习，但这一路的结果不再算异常。
// 结果仍然留着（不是删掉）：风险计算与状态机照常每轮评估，已经开着的事件才能走到恢复
func quietBaselineAnomalies(results []*aiops.AnomalyResult) []*aiops.AnomalyResult {
	out := make([]*aiops.AnomalyResult, len(results))
	for i, r := range results {
		if !r.IsAnomaly {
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

// withoutContainerAnomalies 「容器出问题」关着时去掉这一类确定性异常（其余确定性信号照常）
func withoutContainerAnomalies(results []*aiops.AnomalyResult) []*aiops.AnomalyResult {
	out := results[:0:0]
	for _, r := range results {
		if r.MetricName != containerAnomalyMetric {
			out = append(out, r)
		}
	}
	return out
}
