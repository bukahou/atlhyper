// atlhyper_master_v2/gateway/handler/aiops_ai.go
// AIOps AI 增强 API Handler
package aiops

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/investigate/investigation"
)

// AnalyzeTrigger 深度分析触发接口
type AnalyzeTrigger interface {
	// TriggerAnalysis 异步启动；同一事件已在分析中返回 false；发起的人、说明与 trigger 写入报告
	TriggerAnalysis(req investigation.AnalysisRequest) bool
	// AnalysisStatus 最近一次分析的状态；查不到返回 false
	AnalysisStatus(incidentID string) (investigation.AnalysisJob, bool)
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

// maxAnalyzeBody 发起深度分析的请求体上限（说明最多 MaxAnalysisNote 字）
const maxAnalyzeBody = 4 << 10

// AnalyzeHandler POST /api/v2/aiops/ai/analyze — 手动触发深度分析（可带补充说明：重新调查）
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
		handler.WriteViewError(w, http.StatusServiceUnavailable, handler.CodeAnalysisNotConfigured, "深度分析服务未启用")
		return
	}

	var req struct {
		IncidentID string `json:"incidentId"`
		Note       string `json:"note"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAnalyzeBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.IncidentID == "" || len(req.IncidentID) > 128 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求体不合格（要 incidentId，可带 note）")
		return
	}
	note := strings.TrimSpace(req.Note)
	if utf8.RuneCountInString(note) > investigation.MaxAnalysisNote {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, fmt.Sprintf("说明最多 %d 字", investigation.MaxAnalysisNote))
		return
	}

	// 事件编号在请求体里：交给审计当对象
	middleware.RecordAuditTarget(r.Context(), "", req.IncidentID)
	requester := handler.RequesterOf(r)
	started := h.trigger.TriggerAnalysis(investigation.AnalysisRequest{
		IncidentID: req.IncidentID, Trigger: investigation.TriggerManual,
		// 重新调查时写进提示词：没有名字的人是编号
		RequestedBy: middleware.GetPrincipal(r.Context()).OutsideName, Requester: &requester, Note: note,
	})

	msg := "分析已提交"
	if !started {
		msg = "分析已在进行中"
	}
	handler.WriteJSON(w, http.StatusOK, analyzeAccepted{Message: msg, AlreadyRunning: !started})
}
