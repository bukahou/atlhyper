// atlhyper_master_v2/gateway/handler/auth_me.go
// 当前主体与权限（前端唯一的权限来源）
package handler

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// AuthMeUser 当前登录用户
type AuthMeUser struct {
	ID int64 `json:"id"`
	// Name 怎么称呼（现成的，页面直接用）
	Name string `json:"name"`
	// Username 用户名；第三方账号多半没有，为空串
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Role        int    `json:"role"`
	// Kind local = 凭密码登录（能在这里改密码），social = 经外部账号登录
	Kind string `json:"kind"`
	// Upstream 第三方账号经哪个上游登录；本地账号不返回
	Upstream string `json:"upstream,omitempty"`
}

func authMeUser(u *database.User) AuthMeUser {
	return AuthMeUser{ID: u.ID, Name: u.FriendlyLabel(), Username: u.Username, DisplayName: u.DisplayName, Email: u.Email, Role: u.Role, Kind: u.Kind, Upstream: u.Upstream}
}

// AuthMeResponse 当前主体：访客与身份无效者 user = null、level = 0
type AuthMeResponse struct {
	User        *AuthMeUser `json:"user"`
	Level       int         `json:"level"`
	Permissions []string    `json:"permissions"`
}

// authMeEnvelope GET /api/v2/auth/me 的响应
type authMeEnvelope struct {
	Message string         `json:"message"`
	Data    AuthMeResponse `json:"data"`
}

// AuthMeUserReader 读取用户资料
type AuthMeUserReader interface {
	GetUserByID(ctx context.Context, id int64) (*database.User, error)
}

// AuthMeHandler 当前主体处理器
type AuthMeHandler struct {
	users AuthMeUserReader
}

// NewAuthMeHandler 创建 AuthMeHandler
func NewAuthMeHandler(users AuthMeUserReader) *AuthMeHandler {
	return &AuthMeHandler{users: users}
}

// Get 返回当前主体与权限列表
// GET /api/v2/auth/me
func (h *AuthMeHandler) Get(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	p := middleware.GetPrincipal(r.Context())
	resp := AuthMeResponse{Level: p.Level, Permissions: permissionNames(p.Level)}

	if !p.IsGuest() {
		// 主体已由 Authenticate 校验过；这里只补展示用的资料
		user, err := h.users.GetUserByID(r.Context(), p.UserID)
		if err != nil {
			WriteInternalError(w, "读取当前用户失败", err)
			return
		}
		if user != nil {
			me := authMeUser(user)
			resp.User = &me
		}
	}

	WriteJSON(w, http.StatusOK, authMeEnvelope{Message: "获取成功", Data: resp})
}

func permissionNames(level int) []string {
	perms := middleware.PermissionsFor(level)
	names := make([]string, len(perms))
	for i, p := range perms {
		names[i] = string(p)
	}
	return names
}
