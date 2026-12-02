// atlhyper_master_v2/gateway/handler/aiops_ai.go
// AIOps AI 增强 API Handler
package aiops

import (
	"encoding/json"
	"net/http"

	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/service"
)

// AnalyzeTrigger 深度分析触发接口
type AnalyzeTrigger interface {
	// TriggerAnalysis 异步启动；同一事件已在分析中返回 false；trigger 写入报告
	TriggerAnalysis(incidentID, trigger string) bool
	// AnalysisStatus 最近一次分析的状态；查不到返回 false
	AnalysisStatus(incidentID string) (enricher.AnalysisJob, bool)
}

// AIOpsAIHandler AIOps AI 增强 Handler
type AIOpsAIHandler struct {
	svc     service.Query
	trigger AnalyzeTrigger
}

// NewAIOpsAIHandler 创建 AIOps AI Handler
func NewAIOpsAIHandler(svc service.Query) *AIOpsAIHandler {
	return &AIOpsAIHandler{svc: svc}
}

// SetAnalyzeTrigger 设置深度分析触发器
func (h *AIOpsAIHandler) SetAnalyzeTrigger(t AnalyzeTrigger) {
	h.trigger = t
}

// AnalyzeHandler POST /api/v2/aiops/ai/analyze — 手动触发深度分析
// analyzeAccepted 深度分析已提交（异步；同一事件已在分析中时 alreadyRunning=true）
type analyzeAccepted struct {
	Message        string `json:"message"`
	AlreadyRunning bool   `json:"alreadyRunning"`
}

func (h *AIOpsAIHandler) AnalyzeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	if h.trigger == nil {
		handler.WriteError(w, http.StatusServiceUnavailable, "深度分析服务未启用")
		return
	}

	var req struct {
		IncidentID string `json:"incidentId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.IncidentID == "" {
		handler.WriteError(w, http.StatusBadRequest, "incidentId is required")
		return
	}

	started := h.trigger.TriggerAnalysis(req.IncidentID, enricher.TriggerManual)

	msg := "分析已提交"
	if !started {
		msg = "分析已在进行中"
	}
	handler.WriteJSON(w, http.StatusOK, analyzeAccepted{Message: msg, AlreadyRunning: !started})
}
