package admin

import (
	"context"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/detect/maintenance"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// MaintenanceQuery / MaintenanceOps 本 handler 所需的最小 service 能力
type MaintenanceQuery interface {
	ListMaintenanceWindows(ctx context.Context) ([]model.MaintenanceWindow, error)
	GetMaintenanceWindow(ctx context.Context, id int64) (*model.MaintenanceWindow, error)
}

type MaintenanceOps interface {
	CreateMaintenanceWindow(ctx context.Context, req *model.MaintenanceWindowRequest, createdBy string) (int64, error)
	UpdateMaintenanceWindow(ctx context.Context, id int64, req *model.MaintenanceWindowRequest) error
	DeleteMaintenanceWindow(ctx context.Context, id int64) error
}

// MaintenanceWindowHandler 维护时段：列表、新建、修改（停用）、删除
type MaintenanceWindowHandler struct {
	query MaintenanceQuery
	ops   MaintenanceOps
}

// NewMaintenanceWindowHandler 创建 MaintenanceWindowHandler
func NewMaintenanceWindowHandler(query MaintenanceQuery, ops MaintenanceOps) *MaintenanceWindowHandler {
	return &MaintenanceWindowHandler{query: query, ops: ops}
}

// List 全部维护时段，与填表要用的上限
// GET /api/v2/maintenance-windows
func (h *MaintenanceWindowHandler) List(w http.ResponseWriter, r *http.Request) {
	windows, err := h.query.ListMaintenanceWindows(r.Context())
	if err != nil {
		h.writeError(w, "获取维护时段失败", err)
		return
	}
	if windows == nil {
		windows = []model.MaintenanceWindow{}
	}
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "获取成功", "data": windows, "total": len(windows), "limits": maintenance.Limits()})
}

// Create 新建。创建人取自当前登录的主体，不看请求体
// POST /api/v2/maintenance-windows
func (h *MaintenanceWindowHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req model.MaintenanceWindowRequest
	if !decodeNotifyBody(w, r, &req) {
		return
	}
	createdBy, _ := middleware.GetActorName(r.Context())
	id, err := h.ops.CreateMaintenanceWindow(r.Context(), &req, createdBy)
	if err != nil {
		h.writeError(w, "创建维护时段失败", err)
		return
	}
	recordCreatedID(r.Context(), id)
	writeNotifyData(w, http.StatusCreated, "已创建", h.current(r.Context(), id))
}

// Update 整体替换一条（改、停用）
// PUT /api/v2/maintenance-windows/{id}
func (h *MaintenanceWindowHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := notifyPathID(w, r)
	if !ok {
		return
	}
	var req model.MaintenanceWindowRequest
	if !decodeNotifyBody(w, r, &req) {
		return
	}
	if err := h.ops.UpdateMaintenanceWindow(r.Context(), id, &req); err != nil {
		h.writeError(w, "修改维护时段失败", err)
		return
	}
	writeNotifyData(w, http.StatusOK, "已保存", h.current(r.Context(), id))
}

// Delete 删除一条
// DELETE /api/v2/maintenance-windows/{id}
func (h *MaintenanceWindowHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := notifyPathID(w, r)
	if !ok {
		return
	}
	if err := h.ops.DeleteMaintenanceWindow(r.Context(), id); err != nil {
		h.writeError(w, "删除维护时段失败", err)
		return
	}
	writeNotifyData(w, http.StatusOK, "已删除", nil)
}

// current 写操作成功后读回这一条，随响应带回；读回失败只记日志（写入已生效）
func (h *MaintenanceWindowHandler) current(ctx context.Context, id int64) any {
	item, err := h.query.GetMaintenanceWindow(ctx, id)
	if err != nil {
		notifyLog.Warn("写入成功，但读回维护时段失败", "id", id, "err", err)
		return nil
	}
	if item == nil {
		return nil
	}
	return item
}

func (h *MaintenanceWindowHandler) writeError(w http.ResponseWriter, action string, err error) {
	var problem *model.InputProblem
	switch {
	case errors.As(err, &problem):
		handler.WriteInputProblem(w, http.StatusBadRequest, problem)
	case errors.Is(err, database.ErrMaintenanceWindowNotFound):
		handler.WriteError(w, http.StatusNotFound, "维护时段不存在")
	case errors.Is(err, database.ErrMaintenanceWindowLimitReached):
		handler.WriteError(w, http.StatusConflict, "维护时段的条数已达上限，先删掉不用的")
	default:
		notifyLog.Error(action, "err", err)
		handler.WriteError(w, http.StatusInternalServerError, action)
	}
}
