package handler

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
)

// conformanceReader 只用这两个方法（service.Query 满足）
type conformanceReader interface {
	GetServiceConformance(ctx context.Context, clusterID, namespace, name string, env *string, canSeeNames bool) (*model.ConformanceView, error)
	ListConformance(ctx context.Context, clusterID string, env *string) (*model.ConformanceListView, error)
}

// ConformanceHandler 接入体检：一个服务的（服务详情的卡）与全部服务的一览
type ConformanceHandler struct {
	svc conformanceReader
}

// NewConformanceHandler 创建接入体检 Handler
func NewConformanceHandler(svc conformanceReader) *ConformanceHandler {
	return &ConformanceHandler{svc: svc}
}

// Service GET /api/v2/observe/services/{namespace}/{name}/conformance?cluster_id&env：
// 「收到了但不认识的名字」只给能看链路属性的人（traces.read），其余人只给数（hidden）；集群还没有快照时 404 not_found
func (h *ConformanceHandler) Service(w http.ResponseWriter, r *http.Request) {
	clusterID, ns, name := ClusterIDFromQuery(r), r.PathValue("namespace"), r.PathValue("name")
	if clusterID == "" || ns == "" || name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "要带 cluster_id、命名空间与服务名")
		return
	}
	env, ok := envParam(r)
	if !ok {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "env 太长")
		return
	}
	out, err := h.svc.GetServiceConformance(r.Context(), clusterID, ns, name, env, callerCan(r, middleware.PermTracesRead))
	if err != nil {
		WriteInternalError(w, "读取接入体检失败", err)
		return
	}
	if out == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "这个集群还没有数据")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// List GET /api/v2/observe/conformance?cluster_id&env：全部服务的一览（缺项多的在前）；集群还没有快照时 404 not_found
func (h *ConformanceHandler) List(w http.ResponseWriter, r *http.Request) {
	clusterID := ClusterIDFromQuery(r)
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	env, ok := envParam(r)
	if !ok {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "env 太长")
		return
	}
	out, err := h.svc.ListConformance(r.Context(), clusterID, env)
	if err != nil {
		WriteInternalError(w, "读取接入体检一览失败", err)
		return
	}
	if out == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "这个集群还没有数据")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
