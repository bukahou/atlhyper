// atlhyper_master_v2/gateway/handler/user.go
// 用户管理 Handler
package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/clientip"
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

// LoginFailure 登录失败（401 账号或密码不对 / 429 锁住了）：参数随响应下发，页面照着说
type LoginFailure struct {
	Error string                `json:"error"`
	Code  handler.ViewErrorCode `json:"code"`
	// MaxAttempts 连续错几次会锁、LockMinutes 锁多久（401 时给）
	MaxAttempts int `json:"maxAttempts,omitempty"`
	LockMinutes int `json:"lockMinutes,omitempty"`
	// RetryAfterSeconds 还要等几秒（429 时给，同 Retry-After 头）
	RetryAfterSeconds int `json:"retryAfterSeconds,omitempty"`
}

// wrongCredentials 401：记一次失败，回答里带锁定规则
func (h *UserHandler) wrongCredentials(w http.ResponseWriter, username string) {
	h.lockout.recordFailure(username, h.now())
	handler.WriteJSON(w, http.StatusUnauthorized, LoginFailure{
		Error: "用户名或密码错误", Code: handler.CodeBadCredentials,
		MaxAttempts: loginMaxFails, LockMinutes: int(loginLockFor / time.Minute),
	})
}

// ==================== 请求/响应结构 ====================

// LoginRequest 登录请求
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// UserInfo 用户信息（不含密码）
type UserInfo struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Role        int    `json:"role"`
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

// userListResponse 用户列表
type userListResponse struct {
	Message string    `json:"message"`
	Data    []UserDTO `json:"data"`
}

// ==================== Handler 方法 ====================

// Login 用户登录
// POST /api/v2/user/login
func (h *UserHandler) Login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteError(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	if req.Username == "" || req.Password == "" {
		handler.WriteError(w, http.StatusBadRequest, "用户名和密码不能为空")
		return
	}

	// 查找用户
	// 外部身份账号对密码登录视为不存在（与未知用户名走同一路径）
	user, err := h.querySvc.GetUserByUsernameForPasswordLogin(r.Context(), req.Username)
	if err != nil {
		log.Error("查询用户失败", "err", err)
		handler.WriteError(w, http.StatusInternalServerError, "查询用户失败") // 原因只进日志（此接口未登录也能调）
		return
	}
	if user != nil {
		// 请求本身的主体是访客：账号存在时，成功与失败（密码错、已禁用、锁住）都记到这个人名下，对象也是这个账号
		middleware.RecordAuditSubject(r.Context(), user.ID, user.Username, user.Role)
		middleware.RecordAuditTarget(r.Context(), "", user.Username)
	}
	// 锁住时不再核对密码（锁住期间猜对了也不放行）；账号不存在时同样处理
	if wait := h.lockout.lockedFor(req.Username, h.now()); wait > 0 {
		secs := int((wait + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		handler.WriteJSON(w, http.StatusTooManyRequests, LoginFailure{Error: "账号暂时锁住了", Code: handler.CodeAccountLocked, RetryAfterSeconds: secs})
		return
	}
	if user == nil {
		// 与账号存在时同样核对一次（结果不看）：两种失败的耗时一致
		_ = h.comparePassword(missingUserPasswordHash, []byte(req.Password))
		h.wrongCredentials(w, req.Username)
		return
	}

	// 验证密码
	if err := h.comparePassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		h.wrongCredentials(w, req.Username)
		return
	}
	h.lockout.reset(req.Username)

	// 检查用户状态
	if user.Status != 1 {
		handler.WriteError(w, http.StatusForbidden, "账号已被禁用")
		return
	}

	// 建会话：刷新令牌进 Cookie，访问令牌进响应体
	tokens, err := h.sessions.Start(r.Context(), user, database.AuthMethodPassword)
	if err != nil {
		log.Error("建会话失败", "user", user.ID, "err", err)
		handler.WriteError(w, http.StatusInternalServerError, "登录失败，请稍后重试")
		return
	}

	// 更新登录时间
	if err := h.opsSvc.UpdateUserLastLogin(r.Context(), user.ID, clientip.FromRequest(r, config.GlobalConfig.Server.ClientIPHeader)); err != nil {
		log.Warn("更新最近登录信息失败", "user", user.ID, "err", err)
	}

	handler.WriteSession(w, tokens, "登录成功", h.now())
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

// missingUserPasswordHash 账号不存在时拿来核对一次的假哈希（随机口令、与真实哈希同代价）：
// 两种失败的耗时一致，从耗时看不出账号在不在
var missingUserPasswordHash = []byte("$2a$10$hxDJmqFfBY/bRoMIbm8YueGlHDfb9rnBEZmjNMYr4/sBAAkzqgIiK")
