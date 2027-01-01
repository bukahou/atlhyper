package aiops

import (
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
)

// Chain GET /api/v2/aiops/incidents/{id}/chain：一起事件的故障链（一环一行，共用时间轴）、第一屏要的归纳、
// 事件与变更排在一起的时间线。时间线按看的人的权限裁（与详情同一套）；告警条件设的线只给能看条件阈值的人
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
		detail, err := h.svc.GetAIOpsIncidentDetail(r.Context(), id)
		if err != nil || detail == nil {
			handler.WriteInternalError(w, "读取事件的时间线失败", err)
			return
		}
		if !handler.CanSeeConditionSpecifics(r) {
			out = out.WithoutConditionLine()
		}
		if !handler.CanReadTraceContent(r) {
			out = out.WithoutPeers()
		}
		out.Timeline = model.IncidentTimelineOf(detailFor(r, detail).TimelineView, out.Changes)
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
	// 内容级的几节（调查结论、日志正文、剖析）按调用人的权限裁：查询层据此决定取不取、给不给
	level := middleware.GetPrincipal(r.Context()).Level
	access := model.EvidenceAccess{Can: func(p string) bool { return middleware.Allowed(level, middleware.Permission(p)) }}
	out, err := h.svc.GetLaneEvidence(r.Context(), id, lane, time.Now(), access)
	switch {
	case errors.Is(err, model.ErrIncidentNotFound), errors.Is(err, model.ErrLaneNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case err != nil:
		handler.WriteInternalError(w, "读取证据失败", err)
	default:
		handler.WriteJSON(w, http.StatusOK, out)
	}
}

// Programs GET /api/v2/aiops/incidents/{id}/programs：节点、机器上 CPU、内存、磁盘的事，开始那会儿谁在用（要 programs.read）
func (h *AIOpsIncidentHandler) Programs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" || len(id) > 128 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "事件编号不对")
		return
	}
	out, err := h.svc.GetIncidentPrograms(r.Context(), id, time.Now())
	switch {
	case errors.Is(err, model.ErrIncidentNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case err != nil:
		handler.WriteInternalError(w, "读取谁在用失败", err)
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
	level := middleware.GetPrincipal(r.Context()).Level
	out, err := h.svc.GetIncidentInvestigation(r.Context(), id, func(p string) bool { return middleware.Allowed(level, middleware.Permission(p)) })
	if err != nil {
		handler.WriteInternalError(w, "读取调查结果失败", err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, out.WithOperatorNames(middleware.NamesForPages(r.Context())))
}
