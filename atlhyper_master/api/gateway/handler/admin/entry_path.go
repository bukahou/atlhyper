// atlhyper_master_v2/gateway/handler/admin/entry_path.go
// 入口路径 Handler：设置 → 集群 → 入口路径（自动推的一段 + 声明的清单），声明一项、删一项
package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var entryPathLog = logger.Module("EntryPathHandler")

const maxEntryComponentBody = 4 << 10

// EntryPathHandler 入口路径
type EntryPathHandler struct {
	svc entrypath.EntryPaths // nil = 没接上（503）
}

// NewEntryPathHandler 创建入口路径 Handler
func NewEntryPathHandler(svc entrypath.EntryPaths) *EntryPathHandler {
	return &EntryPathHandler{svc: svc}
}

type entryPathResponse struct {
	Message string               `json:"message"`
	Data    *model.EntryPathView `json:"data"`
}

type entryComponentResponse struct {
	Message string                    `json:"message"`
	Data    *model.EntryComponentView `json:"data"`
}

func (h *EntryPathHandler) ready(w http.ResponseWriter) bool {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusServiceUnavailable, handler.CodeUpstreamUnavailable, "入口路径没有接上")
		return false
	}
	return true
}

// View GET /api/v2/admin/clusters/{clusterId}/entry-path
func (h *EntryPathHandler) View(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	v, err := h.svc.View(r.Context(), r.PathValue(clusterIDPathParam))
	if err != nil {
		writeEntryPathError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, entryPathResponse{Message: "获取成功", Data: v})
}

// Declare POST /api/v2/admin/clusters/{clusterId}/entry-path/components
func (h *EntryPathHandler) Declare(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	var in model.EntryComponentInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxEntryComponentBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求体不合格")
		return
	}
	clusterID := r.PathValue(clusterIDPathParam)
	middleware.RecordAuditCluster(r.Context(), clusterID)
	actor, _ := middleware.GetActorName(r.Context())
	v, err := h.svc.Declare(r.Context(), clusterID, in, actor)
	if err != nil {
		writeEntryPathError(w, err)
		return
	}
	middleware.RecordAuditTarget(r.Context(), v.Namespace, v.Kind+"/"+v.Name)
	handler.WriteJSON(w, http.StatusCreated, entryComponentResponse{Message: "已声明", Data: v})
}

// Remove DELETE /api/v2/admin/clusters/{clusterId}/entry-path/components/{id}
func (h *EntryPathHandler) Remove(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "编号不合格")
		return
	}
	clusterID := r.PathValue(clusterIDPathParam)
	middleware.RecordAuditCluster(r.Context(), clusterID)
	if err := h.svc.Remove(r.Context(), clusterID, id); err != nil {
		writeEntryPathError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]string{"message": "已删除"})
}

// writeEntryPathError 错误 → 状态码与原因代码（⛔ 不比较文案）
func writeEntryPathError(w http.ResponseWriter, err error) {
	var problem *entrypath.InputProblem
	switch {
	case errors.As(err, &problem):
		handler.WriteFieldProblem(w, problem.Field, problem.Problem, problem.Params, "入口路径的声明不合格")
	case errors.Is(err, database.ErrClusterNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "集群未登记")
	case errors.Is(err, model.ErrEntryComponentNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "没有这一项")
	default:
		entryPathLog.Error("入口路径的接口出错", "err", err)
		handler.WriteViewError(w, http.StatusInternalServerError, handler.CodeInternal, "入口路径暂时不可用")
	}
}
