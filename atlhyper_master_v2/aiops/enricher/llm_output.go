// atlhyper_master_v2/aiops/enricher/llm_output.go
// 解析模型输出（后台分析的 JSON、旧做法的深度分析文字）与相似事件
package enricher

import (
	"AtlHyper/atlhyper_master_v2/database"
	"strings"
	"time"
)

// parseAnalysisResult 从 LLM 输出中解析分析报告
func parseAnalysisResult(raw, incidentID string) *SummarizeResponse {
	jsonStr := extractJSON(raw)

	var parsed struct {
		Summary           string `json:"summary"`
		RootCauseAnalysis string `json:"rootCauseAnalysis"`
		Recommendations   []struct {
			Priority int    `json:"priority"`
			Action   string `json:"action"`
			Reason   string `json:"reason"`
			Impact   string `json:"impact"`
		} `json:"recommendations"`
		Confidence float64 `json:"confidence"`
	}

	if err := unmarshalLLMJSON(jsonStr, &parsed); err != nil {
		return &SummarizeResponse{
			IncidentID:  incidentID,
			Summary:     raw,
			GeneratedAt: time.Now().UnixMilli(),
		}
	}

	recs := make([]Recommendation, len(parsed.Recommendations))
	for i, r := range parsed.Recommendations {
		recs[i] = Recommendation{
			Priority: r.Priority,
			Action:   r.Action,
			Reason:   r.Reason,
			Impact:   r.Impact,
		}
	}

	return &SummarizeResponse{
		IncidentID:        incidentID,
		Summary:           parsed.Summary,
		RootCauseAnalysis: parsed.RootCauseAnalysis,
		Recommendations:   recs,
		GeneratedAt:       time.Now().UnixMilli(),
	}
}

// ==================== JSON 解析 ====================

// parseResponse 解析 background LLM 响应为结构化结果
func parseResponse(raw string, incidentID string, historical []*database.AIOpsIncident) (*SummarizeResponse, error) {
	jsonStr := extractJSON(raw)

	var parsed struct {
		Summary           string `json:"summary"`
		RootCauseAnalysis string `json:"rootCauseAnalysis"`
		Recommendations   []struct {
			Priority int    `json:"priority"`
			Action   string `json:"action"`
			Reason   string `json:"reason"`
			Impact   string `json:"impact"`
		} `json:"recommendations"`
		SimilarPattern string `json:"similarPattern"`
	}

	if err := unmarshalLLMJSON(jsonStr, &parsed); err != nil {
		return &SummarizeResponse{
			IncidentID:       incidentID,
			Summary:          raw,
			SimilarIncidents: buildSimilarMatches(historical),
			GeneratedAt:      time.Now().UnixMilli(),
		}, nil
	}

	recommendations := make([]Recommendation, len(parsed.Recommendations))
	for i, r := range parsed.Recommendations {
		recommendations[i] = Recommendation{
			Priority: r.Priority,
			Action:   r.Action,
			Reason:   r.Reason,
			Impact:   r.Impact,
		}
	}

	return &SummarizeResponse{
		IncidentID:        incidentID,
		Summary:           parsed.Summary,
		RootCauseAnalysis: parsed.RootCauseAnalysis,
		Recommendations:   recommendations,
		SimilarIncidents:  buildSimilarMatches(historical),
		GeneratedAt:       time.Now().UnixMilli(),
	}, nil
}

// extractJSON 从 LLM 输出中提取 JSON 内容
func extractJSON(text string) string {
	if start := strings.Index(text, "```json"); start != -1 {
		jsonStart := start + 7
		if end := strings.Index(text[jsonStart:], "```"); end != -1 {
			return strings.TrimSpace(text[jsonStart : jsonStart+end])
		}
	}
	if start := strings.Index(text, "```"); start != -1 {
		codeStart := start + 3
		if end := strings.Index(text[codeStart:], "```"); end != -1 {
			candidate := strings.TrimSpace(text[codeStart : codeStart+end])
			if len(candidate) > 0 && candidate[0] == '{' {
				return candidate
			}
		}
	}
	if start := strings.Index(text, "{"); start != -1 {
		if end := strings.LastIndex(text, "}"); end > start {
			return text[start : end+1]
		}
	}
	return text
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
