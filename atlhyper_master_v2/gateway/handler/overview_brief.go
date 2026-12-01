package handler

import (
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/insight"
)

// OverviewBriefHandler 总览简报
type OverviewBriefHandler struct {
	briefs insight.BriefBuilder
}

// NewOverviewBriefHandler 创建总览简报 Handler
func NewOverviewBriefHandler(briefs insight.BriefBuilder) *OverviewBriefHandler {
	return &OverviewBriefHandler{briefs: briefs}
}

// Brief GET /api/v2/overview/brief?cluster_id=
func (h *OverviewBriefHandler) Brief(w http.ResponseWriter, r *http.Request) {
	clusterID := r.URL.Query().Get("cluster_id")
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	out, err := h.briefs.Brief(r.Context(), clusterID, time.Now())
	switch {
	case errors.Is(err, insight.ErrNotReady):
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "这个集群还没有数据")
	case err != nil:
		WriteError(w, http.StatusInternalServerError, "生成简报失败")
	default:
		WriteJSON(w, http.StatusOK, out)
	}
}
