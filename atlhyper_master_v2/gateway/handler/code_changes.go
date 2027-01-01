package handler

import (
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/code/codechanges"
)

// CodeChangesHandler 代码改动（code.read：提交说明与作者是内容级数据）
type CodeChangesHandler struct {
	svc codechanges.CodeChanges
	now func() time.Time
}

// NewCodeChangesHandler 创建代码改动 Handler；svc 为 nil 时接口 404
func NewCodeChangesHandler(svc codechanges.CodeChanges) *CodeChangesHandler {
	return &CodeChangesHandler{svc: svc, now: time.Now}
}

// Changes GET /api/v2/code/changes?cluster_id&namespace&service&env&from&to&release_only（env 不带 = 不分环境）
func (h *CodeChangesHandler) Changes(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "代码改动没有接上")
		return
	}
	q := r.URL.Query()
	from, to, err := ParseTimeWindow(r, time.Hour, h.now())
	if err != nil {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
		return
	}
	releaseOnly, err := ParseBoolQuery(q, "release_only")
	if err != nil {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
		return
	}
	env, ok := envParam(r)
	if !ok {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "env 太长")
		return
	}
	res, err := h.svc.Changes(r.Context(), codechanges.Query{ClusterID: q.Get("cluster_id"), Namespace: q.Get("namespace"), Service: q.Get("service"), Env: env,
		Workload: q.Get("workload"), From: from, To: to, ReleaseOnly: releaseOnly})
	switch {
	case errors.Is(err, codechanges.ErrInvalidQuery):
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
	case err != nil:
		WriteInternalError(w, "查代码改动失败", err)
	default:
		WriteJSON(w, http.StatusOK, res)
	}
}
