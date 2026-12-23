// user_account_change.go 改一个账号：角色、停用与启用、删除；至少留一个启用中的管理员。

package admin

import (
	"context"
	"encoding/json"
	"net/http"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// UpdateRoleRequest 更新角色请求
type UpdateRoleRequest struct {
	UserID int64 `json:"userId"`
	// Role 必填：0（Member）是有效值，缺了不能当成 0 去降级
	Role *int `json:"role"`
}

// DeleteUserRequest 删除用户请求
type DeleteUserRequest struct {
	UserID int64 `json:"userId"`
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
	if r.Method != http.MethodPost {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req UpdateRoleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.UserID == 0 {
		handler.WriteError(w, http.StatusBadRequest, "用户 ID 不能为空")
		return
	}

	if req.Role == nil || *req.Role < middleware.RoleMember || *req.Role > middleware.RoleAdmin {
		handler.WriteError(w, http.StatusBadRequest, "role 必填，取 0–3")
		return
	}
	role := *req.Role

	// 查找用户
	user, ok := h.managedUser(w, r.Context(), req.UserID)
	if !ok {
		return
	}

	// 降级最后一个启用中的管理员会让系统里没有人能再管理用户
	if role < middleware.RoleAdmin && !h.keepsAnActiveAdmin(w, r.Context(), user) {
		return
	}

	// 更新角色
	user.Role = role
	if err := h.opsSvc.UpdateUser(r.Context(), user); err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "更新角色失败")
		return
	}

	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "角色更新成功",
	})
}

// Delete 删除用户
// POST /api/v2/user/delete
func (h *UserHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req DeleteUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.UserID == 0 {
		handler.WriteError(w, http.StatusBadRequest, "用户 ID 不能为空")
		return
	}

	// 获取当前操作者 ID
	operatorID, ok := middleware.GetUserID(r.Context())
	if !ok {
		handler.WriteError(w, http.StatusUnauthorized, "无法获取当前用户信息")
		return
	}

	// 不能删除自己
	if req.UserID == operatorID {
		handler.WriteError(w, http.StatusBadRequest, "不能删除自己")
		return
	}

	// 检查用户是否存在
	user, ok := h.managedUser(w, r.Context(), req.UserID)
	if !ok {
		return
	}

	// 不能删除最后一个启用中的管理员（此前按写死的用户名 "admin" 判断，而管理员用户名是配置项）
	if !h.keepsAnActiveAdmin(w, r.Context(), user) {
		return
	}

	// 删除用户
	if err := h.opsSvc.DeleteUser(r.Context(), req.UserID); err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "删除用户失败")
		return
	}

	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "用户删除成功",
	})
}

// UpdateStatus 更新用户状态（启用/禁用）
// POST /api/v2/user/update-status
func (h *UserHandler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req UpdateStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.UserID == 0 {
		handler.WriteError(w, http.StatusBadRequest, "用户 ID 不能为空")
		return
	}

	if req.Status == nil || (*req.Status != 0 && *req.Status != 1) {
		handler.WriteError(w, http.StatusBadRequest, "status 必填，取 0 或 1")
		return
	}
	status := *req.Status

	// 获取当前操作者 ID
	operatorID, ok := middleware.GetUserID(r.Context())
	if !ok {
		handler.WriteError(w, http.StatusUnauthorized, "无法获取当前用户信息")
		return
	}

	// 不能禁用自己
	if req.UserID == operatorID && status == 0 {
		handler.WriteError(w, http.StatusBadRequest, "不能禁用自己")
		return
	}

	// 查找用户
	user, ok := h.managedUser(w, r.Context(), req.UserID)
	if !ok {
		return
	}

	// 不能禁用最后一个启用中的管理员
	if status == 0 && !h.keepsAnActiveAdmin(w, r.Context(), user) {
		return
	}

	// 更新状态
	user.Status = status
	if err := h.opsSvc.UpdateUser(r.Context(), user); err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "更新状态失败")
		return
	}

	statusText := "已启用"
	if status == 0 {
		statusText = "已禁用"
	}

	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "用户" + statusText,
	})
}

// managedUser 取用户管理要操作的账号。用户管理只管人：不存在、或该 id 是服务账号时都已写出 404 并返回 false
func (h *UserHandler) managedUser(w http.ResponseWriter, ctx context.Context, id int64) (*database.User, bool) {
	user, err := h.querySvc.GetUserByID(ctx, id)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询用户失败")
		return nil, false
	}
	if user == nil || user.IsServiceAccount() {
		handler.WriteError(w, http.StatusNotFound, "用户不存在")
		return nil, false
	}
	// 审计「对象」：被改的那个账号（请求体里只有编号）
	middleware.RecordAuditTarget(ctx, "", user.Username)
	return user, true
}

// keepsAnActiveAdmin 删除 / 禁用 / 降级 target 之后系统里是否还有启用中的管理员；没有时已写出 409 并返回 false
func (h *UserHandler) keepsAnActiveAdmin(w http.ResponseWriter, ctx context.Context, target *database.User) bool {
	if !isActiveAdmin(target) {
		return true
	}
	users, err := h.querySvc.ListUsers(ctx)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询用户失败")
		return false
	}
	if activeAdminCount(users) <= 1 {
		handler.WriteError(w, http.StatusConflict, "这是最后一个启用中的管理员，不能删除、禁用或降级")
		return false
	}
	return true
}

func isActiveAdmin(u *database.User) bool {
	return u.Role == middleware.RoleAdmin && u.Status == userStatusActive
}

// activeAdminCount 启用中的管理员人数
func activeAdminCount(users []*database.User) int {
	n := 0
	for _, u := range users {
		if isActiveAdmin(u) {
			n++
		}
	}
	return n
}

// userStatusActive 用户启用中（database.User.Status：1=Active, 0=Disabled）
const userStatusActive = 1
