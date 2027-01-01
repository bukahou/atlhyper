// similar_incidents.go 历史上同一对象的事件：摘要结果里列出来的那几起
package investigation

import (
	"AtlHyper/atlhyper_master/store/database"
	"slices"
	"time"
)

// SimilarMatch 相似事件匹配
type SimilarMatch struct {
	IncidentID string `json:"incidentId"`
	RootCause  string `json:"rootCause"`
	OccurredAt string `json:"occurredAt"`
}

// buildSimilarMatches 从历史事件构建相似事件列表
func buildSimilarMatches(historical []*database.AIOpsIncident) []SimilarMatch {
	if len(historical) == 0 {
		return []SimilarMatch{}
	}

	matches := make([]SimilarMatch, 0, len(historical))
	for _, inc := range historical {
		matches = append(matches, SimilarMatch{
			IncidentID: inc.ID,
			RootCause:  inc.RootCause,
			OccurredAt: inc.StartedAt.Format(time.RFC3339),
		})
	}
	return matches
}

// excludeIncident 从历史列表中去掉当前事件本身（按根因实体查询会把它自己查出来）
func excludeIncident(list []*database.AIOpsIncident, id string) []*database.AIOpsIncident {
	out := make([]*database.AIOpsIncident, 0, len(list))
	for _, inc := range list {
		if inc.ID != id {
			out = append(out, inc)
		}
	}
	return out
}

// withoutExpected 去掉计划内的中断：给模型看的「这个对象以前出过的事件」不含它们，否则次数会把发布也算成故障
func withoutExpected(list []*database.AIOpsIncident) []*database.AIOpsIncident {
	return slices.DeleteFunc(slices.Clone(list), (*database.AIOpsIncident).IsExpected)
}
