package k8s

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
)

// opsPreviewReader 只用这一个方法（service.Query 满足）
type opsPreviewReader interface {
	GetOpsPreview(ctx context.Context, clusterID string, req model.OpsPreviewRequest) (*model.OpsPreview, error)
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
	clusterID, kind, action, namespace, name := handler.ClusterIDFromQuery(r), q.Get("kind"), q.Get("action"), q.Get("namespace"), q.Get("name")
	if clusterID == "" || kind == "" || action == "" || name == "" || (kind != "node" && namespace == "") {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "要带 cluster_id、kind、action、name；node 以外还要带 namespace")
		return
	}
	req := model.OpsPreviewRequest{Kind: kind, Action: action, Namespace: namespace, Name: name}
	if raw := q.Get("replicas"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 32)
		replicas := int32(n)
		if err != nil || action != "scale" || (command.ScaleParams{Replicas: &replicas}).Validate() != nil {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "replicas 只在调副本数时给，且要是允许范围内的整数")
			return
		}
		req.Replicas = &replicas
	}
	out, err := h.svc.GetOpsPreview(r.Context(), clusterID, req)
	switch {
	case errors.Is(err, model.ErrPreviewNotAllowed):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrPreviewTargetNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "读取操作预览失败")
	case out == nil:
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个集群还没有数据")
	default:
		handler.WriteJSON(w, http.StatusOK, out)
	}
}
