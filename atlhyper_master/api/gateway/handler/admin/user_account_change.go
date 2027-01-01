// user_account_change.go 改一个账号：等级、停用与启用、删除；退出他的登录。

package admin

import (
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/handler/account"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/store/database"
)

// UpdateRoleRequest 更新角色请求
type UpdateRoleRequest struct {
	UserID int64 `json:"userId"`
	// Role 必填：0（Member）是有效值，缺了不能当成 0 去降级
	Role *int `json:"role"`
}

// UpdateStatusRequest 更新用户状态请求
type UpdateStatusRequest struct {
	UserID int64 `json:"userId"`
	// Status 必填：1=Active, 0=Disabled；缺了不能当成 0 去禁用
	Status *int `json:"status"`
}

// UpdateRole 更新用户角色
// POST /api/v2/user/update-role
func (h *UserHandler) UpdateRole(w http.ResponseWriter, r *http.Request) {
	var req UpdateRoleRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Role == nil || *req.Role < middleware.RoleMember || *req.Role > middleware.RoleAdmin {
		handler.WriteFieldError(w, "role", "role 必填，取 0–3")
		return
	}
	if !h.auditTarget(w, r, req.UserID) {
		return
	}
	if err := h.opsSvc.ChangeUserRole(r.Context(), operatorOf(r), req.UserID, *req.Role); err != nil {
		writeFailure(w, r, err)
		return
	}
	writeDone(w, "角色更新成功")
}

// UpdateStatus 更新用户状态（启用/禁用）；不能禁用自己
// POST /api/v2/user/update-status
func (h *UserHandler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	var req UpdateStatusRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Status == nil || (*req.Status != database.UserStatusDisabled && *req.Status != database.UserStatusActive) {
		handler.WriteFieldError(w, "status", "status 必填，取 0 或 1")
		return
	}
	if !h.auditTarget(w, r, req.UserID) {
		return
	}
	if err := h.opsSvc.ChangeUserStatus(r.Context(), operatorOf(r), req.UserID, *req.Status); err != nil {
		writeFailure(w, r, err)
		return
	}
	if *req.Status == database.UserStatusDisabled {
		writeDone(w, "用户已禁用")
		return
	}
	writeDone(w, "用户已启用")
}

// EndLogins 退出一个成员的全部网页登录、断开他连着的外部程序，不改他的账号；不能对自己
// POST /api/v2/user/end-logins
func (h *UserHandler) EndLogins(w http.ResponseWriter, r *http.Request) {
	var req UserIDRequest
	if !decode(w, r, &req) || !h.auditTarget(w, r, req.UserID) {
		return
	}
	ended, err := h.opsSvc.EndMemberLogins(r.Context(), operatorOf(r), req.UserID)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	account.WriteEndedLogins(w, ended)
}

// Delete 删除用户；不能删除自己
// POST /api/v2/user/delete
func (h *UserHandler) Delete(w http.ResponseWriter, r *http.Request) {
	var req UserIDRequest
	if !decode(w, r, &req) || !h.auditTarget(w, r, req.UserID) {
		return
	}
	if err := h.opsSvc.DeleteUser(r.Context(), operatorOf(r), req.UserID); err != nil {
		writeFailure(w, r, err)
		return
	}
	writeDone(w, "用户删除成功")
}
