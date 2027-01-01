package core

import "AtlHyper/atlhyper_master/shared/aiops"

// mergeAnomalyResults 合并 EMA 路径和确定性路径的异常结果
// 同一 EntityKey+MetricName 时取 Score 更高者
func mergeAnomalyResults(emaResults []*aiops.AnomalyResult, deterministicResults []*aiops.AnomalyResult) []*aiops.AnomalyResult {
	if len(deterministicResults) == 0 {
		return emaResults
	}

	// 用 entityKey|metricName 做索引
	index := make(map[string]int, len(emaResults))
	for i, r := range emaResults {
		key := r.EntityKey + "|" + r.MetricName
		index[key] = i
	}

	for _, dr := range deterministicResults {
		key := dr.EntityKey + "|" + dr.MetricName
		if idx, exists := index[key]; exists {
			// 同指标：取 Score 更高者
			if dr.Score > emaResults[idx].Score {
				emaResults[idx] = dr
			}
		} else {
			emaResults = append(emaResults, dr)
			index[key] = len(emaResults) - 1
		}
	}

	return emaResults
}
