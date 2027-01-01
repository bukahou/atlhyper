package handler

import (
	"errors"
	"net/http"
	"strconv"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
)

// SearchHandler ⌘K 搜索（C7）
type SearchHandler struct {
	svc service.QuerySearch
}

// NewSearchHandler 创建搜索 Handler
func NewSearchHandler(svc service.QuerySearch) *SearchHandler {
	return &SearchHandler{svc: svc}
}

// Search GET /api/v2/search?cluster_id=&q=&limit=
func (h *SearchHandler) Search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clusterID := q.Get("cluster_id")
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	limit := 0
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > model.MaxSearchLimit {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "limit 要在 1–50 之间")
			return
		}
		limit = n
	}
	res, err := h.svc.Search(r.Context(), clusterID, q.Get("q"), limit, callerCan(r, middleware.PermTracesRead))
	switch {
	case errors.Is(err, model.ErrSearchQuery):
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
	case err != nil:
		WriteError(w, http.StatusInternalServerError, "搜索失败")
	default:
		WriteJSON(w, http.StatusOK, res)
	}
}
