package infra

import (
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/onboard/envcheck"
	"AtlHyper/atlhyper_master/shared/model"
)

const maxDismissBody = 4 << 10

// EnvironmentHandler 环境体检：整页、别的页面要的那几句、设置 · 集群里的一格
type EnvironmentHandler struct {
	svc envcheck.Checker // nil = 没有接上（返回 404）
}

// NewEnvironmentHandler 创建环境体检 Handler
func NewEnvironmentHandler(svc envcheck.Checker) *EnvironmentHandler {
	return &EnvironmentHandler{svc: svc}
}

// Check GET /api/v2/environment
func (h *EnvironmentHandler) Check(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := h.cluster(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Check(r.Context(), clusterID)
	h.write(w, out, err)
}

// Brief GET /api/v2/environment/brief
func (h *EnvironmentHandler) Brief(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := h.cluster(w, r)
	if !ok {
		return
	}
	userID, _ := middleware.GetUserID(r.Context())
	out, err := h.svc.Brief(r.Context(), clusterID, userID)
	h.write(w, out, err)
}

// Clusters GET /api/v2/environment/clusters
func (h *EnvironmentHandler) Clusters(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	out, err := h.svc.Clusters(r.Context())
	h.write(w, map[string]any{"clusters": out}, err)
}

// Dismiss PUT /api/v2/environment/dismissed
func (h *EnvironmentHandler) Dismiss(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	var in model.EnvironmentDismissInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDismissBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || in.ClusterID == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "clusterId 与 items 都要给")
		return
	}
	middleware.RecordAuditCluster(r.Context(), in.ClusterID)
	userID, _ := middleware.GetUserID(r.Context())
	if err := h.svc.Dismiss(r.Context(), userID, in.ClusterID, in.Items); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *EnvironmentHandler) ready(w http.ResponseWriter) bool {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "环境体检没有接上")
		return false
	}
	return true
}

func (h *EnvironmentHandler) cluster(w http.ResponseWriter, r *http.Request) (string, bool) {
	if !h.ready(w) {
		return "", false
	}
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return "", false
	}
	return clusterID, true
}

func (h *EnvironmentHandler) write(w http.ResponseWriter, out any, err error) {
	if err != nil {
		h.fail(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

func (h *EnvironmentHandler) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, envcheck.ErrNoCluster):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNoSnapshot, "这个集群还没有数据")
	case errors.Is(err, envcheck.ErrInvalidItems):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "没有这几样")
	default:
		handler.WriteInternalError(w, "环境体检失败", err)
	}
}
