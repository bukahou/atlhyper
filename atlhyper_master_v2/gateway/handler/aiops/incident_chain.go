package aiops

import (
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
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
		handler.WriteError(w, http.StatusInternalServerError, "读取故障链失败")
	default:
		handler.WriteJSON(w, http.StatusOK, out)
	}
}
