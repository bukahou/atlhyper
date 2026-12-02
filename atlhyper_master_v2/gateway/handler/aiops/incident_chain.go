package aiops

import (
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
)

// Chain GET /api/v2/aiops/incidents/{id}/chain：一起事件的故障链（一环一行，共用时间轴）
func (h *AIOpsIncidentHandler) Chain(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" || len(id) > 128 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "事件编号不对")
		return
	}
	out, err := h.svc.GetIncidentChain(r.Context(), id, time.Now())
	switch {
	case errors.Is(err, model.ErrIncidentNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case err != nil:
		handler.WriteInternalError(w, "读取故障链失败", err)
	default:
		handler.WriteJSON(w, http.StatusOK, out)
	}
}

// Evidence GET /api/v2/aiops/incidents/{id}/evidence?lane=<实体键>：故障链一环的证据。
// 实体键里有斜杠，放在查询参数里而不是路径里
func (h *AIOpsIncidentHandler) Evidence(w http.ResponseWriter, r *http.Request) {
	id, lane := r.PathValue("id"), r.URL.Query().Get("lane")
	if id == "" || len(id) > 128 || lane == "" || len(lane) > 512 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "要给事件编号与 lane（这一环的实体键）")
		return
	}
	// 调查结论是大模型写的话，与调查接口同一个权限
	withInvestigation := middleware.Allowed(middleware.GetPrincipal(r.Context()).Level, middleware.PermAIAnalyze)
	out, err := h.svc.GetLaneEvidence(r.Context(), id, lane, time.Now(), withInvestigation)
	switch {
	case errors.Is(err, model.ErrIncidentNotFound), errors.Is(err, model.ErrLaneNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case err != nil:
		handler.WriteInternalError(w, "读取证据失败", err)
	default:
		handler.WriteJSON(w, http.StatusOK, out)
	}
}

// Investigation GET /api/v2/aiops/incidents/{id}/investigation：事件最近一次调查（要 ai.analyze）
func (h *AIOpsIncidentHandler) Investigation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" || len(id) > 128 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "事件编号不对")
		return
	}
	out, err := h.svc.GetIncidentInvestigation(r.Context(), id)
	if err != nil {
		handler.WriteInternalError(w, "读取调查结果失败", err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}
