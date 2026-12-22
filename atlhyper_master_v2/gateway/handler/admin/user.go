// atlhyper_master_v2/gateway/handler/user.go
// 用户管理 Handler
package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/common/logger"

	"golang.org/x/crypto/bcrypt"
)

var log = logger.Module("UserHandler")

// UserQuery / UserOps 本 handler 所需的最小 service 能力。
// Gateway 不直接持有 database repository，读写都经 service 层。
// 密码哈希与权限校验仍在本 handler，service 只负责数据存取。
type UserQuery interface {
	GetUserByID(ctx context.Context, id int64) (*database.User, error)
	GetUserByUsername(ctx context.Context, username string) (*database.User, error)
	GetUserByUsernameForPasswordLogin(ctx context.Context, username string) (*database.User, error)
	ListUsers(ctx context.Context) ([]*database.User, error)
	ListFederatedUserIDs(ctx context.Context) (map[int64]bool, error)
}

type UserOps interface {
	CreateUser(ctx context.Context, user *database.User) error
	UpdateUser(ctx context.Context, user *database.User) error
	DeleteUser(ctx context.Context, id int64) error
	UpdateUserLastLogin(ctx context.Context, id int64, ip string) error
}

// UserHandler 用户管理 Handler
type UserHandler struct {
	querySvc UserQuery
	opsSvc   UserOps
	sessions handler.SessionStarter // 登录成功后建会话；只有登录用到
	lockout  *loginLockout
	now      func() time.Time
	// comparePassword 核对口令与库里的哈希（测试里换成计数的包装）
	comparePassword func(hash, password []byte) error
}

// NewUserHandler 创建 UserHandler；sessions 只在登录时用（用户管理的其余接口不需要）
func NewUserHandler(querySvc UserQuery, opsSvc UserOps, sessions handler.SessionStarter) *UserHandler {
	return &UserHandler{querySvc: querySvc, opsSvc: opsSvc, sessions: sessions, lockout: newLoginLockout(), now: time.Now,
		comparePassword: bcrypt.CompareHashAndPassword}
}

// UserDTO 用户详情（用于列表）
type UserDTO struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Role        int    `json:"role"`
	Status      int    `json:"status"` // 1=Active, 0=Disabled
	CreatedAt   string `json:"createdAt"`
	Federated   bool   `json:"federated"` // 经外部身份（OIDC）登录建立的账号
	// LastLoginAt 最近一次登录（UTC RFC 3339）；没登录过不返回
	LastLoginAt string `json:"lastLoginAt,omitempty"`
	// LastActiveAdmin 最后一个启用中的管理员：删除、禁用、降级都会被拒绝（409）
	LastActiveAdmin bool `json:"lastActiveAdmin"`
}

// RegisterRequest 注册请求（仅 Admin 可调用）
type RegisterRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	// Role 0=Member, 1=Viewer, 2=Operator, 3=Admin；不填（null）时为 Viewer。0 是有效值，⛔ 不当作没填
	Role *int `json:"role"`
}

// userListResponse 用户列表
type userListResponse struct {
	Message string    `json:"message"`
	Data    []UserDTO `json:"data"`
}

// Register 用户注册
// POST /api/v2/user/register
func (h *UserHandler) Register(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if p := newUserProblem(req.Username, req.Password); p != nil {
		handler.WriteFieldProblem(w, p.field, p.problem, p.params, p.message)
		return
	}
	middleware.RecordAuditTarget(r.Context(), "", req.Username)

	// 检查用户名是否已存在
	existing, err := h.querySvc.GetUserByUsername(r.Context(), req.Username)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询用户失败")
		return
	}
	if existing != nil {
		handler.WriteError(w, http.StatusConflict, "用户名已存在")
		return
	}

	// 加密密码
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "密码加密失败")
		return
	}

	// 不填角色时为 Viewer
	role := middleware.RoleViewer
	if req.Role != nil {
		role = *req.Role
	}
	if role < middleware.RoleMember || role > middleware.RoleAdmin {
		handler.WriteError(w, http.StatusBadRequest, "无效的角色值")
		return
	}

	// 创建用户
	user := &database.User{
		Username:     req.Username,
		PasswordHash: string(hashedPassword),
		DisplayName:  req.DisplayName,
		Email:        req.Email,
		Role:         role,
		Status:       1, // 默认启用
	}

	if err := h.opsSvc.CreateUser(r.Context(), user); err != nil {
		log.Error("创建用户失败", "err", err)
		handler.WriteError(w, http.StatusInternalServerError, "创建用户失败")
		return
	}

	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "注册成功",
		"data": UserInfo{
			ID:          user.ID,
			Username:    user.Username,
			DisplayName: user.DisplayName,
			Email:       user.Email,
			Role:        user.Role,
		},
	})
}

// List 获取用户列表
// GET /api/v2/user/list
func (h *UserHandler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	users, err := h.querySvc.ListUsers(r.Context())
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "获取用户列表失败")
		return
	}

	federated, err := h.querySvc.ListFederatedUserIDs(r.Context())
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "获取用户列表失败")
		return
	}

	// 转换为 UserDTO
	activeAdmins := activeAdminCount(users)
	result := make([]UserDTO, 0, len(users))
	for _, u := range users {
		dto := UserDTO{
			ID:          u.ID,
			Username:    u.Username,
			DisplayName: u.DisplayName,
			Email:       u.Email,
			Role:        u.Role,
			Status:      u.Status,
			CreatedAt:   u.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
			Federated:   federated[u.ID],
			// 与 keepsAnActiveAdmin 同一判据：它是启用中的管理员且只剩它一个
			LastActiveAdmin: isActiveAdmin(u) && activeAdmins <= 1,
		}
		if u.LastLoginAt != nil {
			dto.LastLoginAt = u.LastLoginAt.UTC().Format(time.RFC3339)
		}
		result = append(result, dto)
	}

	handler.WriteJSON(w, http.StatusOK, userListResponse{Message: "获取成功", Data: result})
}
