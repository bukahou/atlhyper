package handler

import (
	"context"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master_v2/model"
)

// opsPreviewReader 只用这一个方法（service.Query 满足）
type opsPreviewReader interface {
	GetOpsPreview(ctx context.Context, clusterID, kind, action, namespace, name string) (*model.OpsPreview, error)
}

// OpsPreviewHandler GET /api/v2/ops/preview
type OpsPreviewHandler struct {
	svc opsPreviewReader
}

// NewOpsPreviewHandler 创建写操作预览 Handler
func NewOpsPreviewHandler(svc opsPreviewReader) *OpsPreviewHandler {
	return &OpsPreviewHandler{svc: svc}
}

// Get 写操作弹窗里的事实与提醒（只读，不下发任何指令）。node 不带 namespace，其余要带
func (h *OpsPreviewHandler) Get(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clusterID, kind, action, namespace, name := ClusterIDFromQuery(r), q.Get("kind"), q.Get("action"), q.Get("namespace"), q.Get("name")
	if clusterID == "" || kind == "" || action == "" || name == "" || (kind != "node" && namespace == "") {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "要带 cluster_id、kind、action、name；node 以外还要带 namespace")
		return
	}
	out, err := h.svc.GetOpsPreview(r.Context(), clusterID, kind, action, namespace, name)
	switch {
	case errors.Is(err, model.ErrPreviewNotAllowed):
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrPreviewTargetNotFound):
		WriteViewError(w, http.StatusNotFound, CodeNotFound, err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, "读取操作预览失败")
	case out == nil:
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "这个集群还没有数据")
	default:
		writeJSON(w, http.StatusOK, out)
	}
}
