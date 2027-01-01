package k8s

import (
	"errors"
	"net/http"
	"strconv"

	"AtlHyper/atlhyper_master/api/gateway/handler"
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
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	limit := 0
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > model.MaxSearchLimit {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "limit 要在 1–50 之间")
			return
		}
		limit = n
	}
	res, err := h.svc.Search(r.Context(), clusterID, q.Get("q"), limit, handler.CallerCan(r, middleware.PermTracesRead))
	switch {
	case errors.Is(err, model.ErrSearchQuery):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "搜索失败")
	default:
		handler.WriteJSON(w, http.StatusOK, res)
	}
}
