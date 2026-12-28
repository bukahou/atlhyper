// atlhyper_master_v2/gateway/handler/admin/user.go
// 成员管理：列表、建号、给设定码、解锁。能不能做由 service 判（operations/user.go），出错怎么回答在 account.WriteFailure
package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/accountname"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
)

var log = logger.Module("UserHandler")

// UserQuery / UserOps 本 handler 所需的最小 service 能力（读写都经 service 层）
type UserQuery interface {
	GetUserByID(ctx context.Context, id int64) (*database.User, error)
	ListUsers(ctx context.Context) ([]*database.User, error)
	LocalAccountStates(ctx context.Context, users []*database.User) (map[int64]localaccounts.AccountState, error)
}

type UserOps interface {
	CreateMember(ctx context.Context, by model.Operator, n localaccounts.NewAccount) (id int64, code *localaccounts.SetupCode, err error)
	IssueSetupCode(ctx context.Context, by model.Operator, userID int64, revokeNow bool) (*localaccounts.SetupCode, error)
	ChangeUserRole(ctx context.Context, by model.Operator, userID int64, role int) error
	ChangeUserStatus(ctx context.Context, by model.Operator, userID int64, status int) error
	UnlockUser(ctx context.Context, by model.Operator, userID int64) error
	DeleteUser(ctx context.Context, by model.Operator, userID int64) error
}

// UserHandler 成员管理 Handler
type UserHandler struct {
	querySvc UserQuery
	opsSvc   UserOps
	now      func() time.Time
}

// NewUserHandler 创建 UserHandler
func NewUserHandler(querySvc UserQuery, opsSvc UserOps) *UserHandler {
	return &UserHandler{querySvc: querySvc, opsSvc: opsSvc, now: time.Now}
}

// operatorOf 动手的人：这次请求凭的那条登录
func operatorOf(r *http.Request) model.Operator {
	p := middleware.GetPrincipal(r.Context())
	return model.Operator{UserID: p.UserID, Kind: p.Kind, Upstream: p.Upstream, AuthenticatedAt: p.AuthenticatedAt}
}

// writeFailure 成员管理没成
func writeFailure(w http.ResponseWriter, r *http.Request, err error) {
	account.WriteFailure(r.Context(), w, err, account.SignedIn, account.Rules{})
}

// UserDTO 用户详情（用于列表）
type UserDTO struct {
	ID int64 `json:"id"`
	// Name 怎么称呼（现成的，页面直接用）
	Name string `json:"name"`
	// Username 用户名；第三方账号多半没有，为空串
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Role        int    `json:"role"`
	Status      int    `json:"status"` // 1=Active, 0=Disabled
	CreatedAt   string `json:"createdAt"`
	// Kind local = 凭口令登录，social = 经外部身份登录
	Kind string `json:"kind"`
	// Upstream 第三方账号经哪个上游登录；本地账号不返回
	Upstream string `json:"upstream,omitempty"`
	// LastLoginAt 最近一次登录（UTC RFC 3339）；没登录过不返回
	LastLoginAt string `json:"lastLoginAt,omitempty"`
	// LastActiveAdmin 最后一个启用中的管理员：删除、禁用、降级都会被拒绝（409）
	LastActiveAdmin bool `json:"lastActiveAdmin"`
	// PasswordSet 本地账号设过密码没有（没设过 = 还没用管理员给的码设，或被按「怀疑被盗」收回了）；第三方账号为 false
	PasswordSet bool `json:"passwordSet"`
	// LockedUntil 连续输错锁到什么时候（UTC RFC 3339）；没锁不返回
	LockedUntil string `json:"lockedUntil,omitempty"`
	// CanIssueSetupCode 现在看列表的人能不能给他发设定码（自己、管理员、第三方账号、停用的不能）
	CanIssueSetupCode bool `json:"canIssueSetupCode"`
}

// userListResponse 用户列表
type userListResponse struct {
	Message string    `json:"message"`
	Data    []UserDTO `json:"data"`
}

// List 获取用户列表
// GET /api/v2/user/list
func (h *UserHandler) List(w http.ResponseWriter, r *http.Request) {
	users, err := h.querySvc.ListUsers(r.Context())
	if err != nil {
		handler.WriteInternalError(w, "获取用户列表失败", err)
		return
	}
	states, err := h.querySvc.LocalAccountStates(r.Context(), users)
	if err != nil {
		handler.WriteInternalError(w, "获取用户列表失败", err)
		return
	}
	operator, activeAdmins := operatorOf(r).UserID, activeAdminCount(users)
	result := make([]UserDTO, 0, len(users))
	for _, u := range users {
		dto := UserDTO{
			ID: u.ID, Name: u.FriendlyLabel(), Username: u.Username, DisplayName: u.DisplayName, Email: u.Email,
			Role: u.Role, Status: u.Status, Kind: u.Kind, Upstream: u.Upstream,
			CreatedAt:         u.CreatedAt.Format(time.RFC3339),
			LastActiveAdmin:   isActiveAdmin(u) && activeAdmins <= 1,
			PasswordSet:       states[u.ID].HasPassword,
			CanIssueSetupCode: u.Status == database.UserStatusActive && localaccounts.RefuseSetupCode(operator, u) == "",
		}
		if u.LastLoginAt != nil {
			dto.LastLoginAt = u.LastLoginAt.UTC().Format(time.RFC3339)
		}
		if until := states[u.ID].LockedUntil; !until.IsZero() {
			dto.LockedUntil = until.UTC().Format(time.RFC3339)
		}
		result = append(result, dto)
	}
	handler.WriteJSON(w, http.StatusOK, userListResponse{Message: "获取成功", Data: result})
}

// isActiveAdmin、activeAdminCount 只为在列表里标出最后一个；真正拦住的是改库的语句
func isActiveAdmin(u *database.User) bool {
	return u.Role == middleware.RoleAdmin && u.Status == database.UserStatusActive
}

func activeAdminCount(users []*database.User) int {
	n := 0
	for _, u := range users {
		if isActiveAdmin(u) {
			n++
		}
	}
	return n
}

// SetupCodeView 刚发出来的设定码。⛔ 只在这一个响应里出现
type SetupCodeView struct {
	Username string `json:"username"`
	Code     string `json:"code"`
	// Link 直接打开就填好登录名与码的地址；没配 MASTER_PUBLIC_URL 时只有路径，页面补上自己的地址
	Link      string `json:"link"`
	ExpiresAt string `json:"expiresAt"`
	// EndedSessions 按「怀疑被盗」重置时，他的登录退出了几条
	EndedSessions int `json:"endedSessions"`
}

func setupCodeView(c *localaccounts.SetupCode) *SetupCodeView {
	if c == nil {
		return nil
	}
	return &SetupCodeView{Username: c.Username, Code: c.Code, Link: c.Link, ExpiresAt: c.ExpiresAt.UTC().Format(time.RFC3339), EndedSessions: c.EndedSessions}
}

// noStore 带着设定码的响应不许任何一层缓存
func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }

// RegisterRequest 建号请求。没有密码：本人凭交回来的设定码自己设
type RegisterRequest struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	// Role 0=Member, 1=Viewer, 2=Operator, 3=Admin；不填（null）时为 Viewer。0 是有效值，⛔ 不当作没填
	Role *int `json:"role"`
}

// CreatedUser 建好的账号与给他设密码的码
type CreatedUser struct {
	UserID int64 `json:"userId"`
	// SetupCode 为 null = 账号建好了，码没发出来：在列表里再给他发一次
	SetupCode *SetupCodeView `json:"setupCode"`
}

// Register 新建一个本地账号
// POST /api/v2/user/register
func (h *UserHandler) Register(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var req RegisterRequest
	if !decode(w, r, &req) {
		return
	}
	if !validUsername(w, req.Username) {
		return
	}
	middleware.RecordAuditTarget(r.Context(), "", req.Username)
	role := middleware.RoleViewer
	if req.Role != nil {
		role = *req.Role
	}
	if role < middleware.RoleMember || role > middleware.RoleAdmin {
		handler.WriteFieldError(w, "role", "role 取 0–3")
		return
	}
	id, code, err := h.opsSvc.CreateMember(r.Context(), operatorOf(r), localaccounts.NewAccount{Username: req.Username, DisplayName: req.DisplayName, Email: req.Email, Role: role})
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "用户已新建", "data": CreatedUser{UserID: id, SetupCode: setupCodeView(code)}})
}

// validUsername 账号名的规则（accountname）比内核的多一条「以字母或数字开头」；不合格时已写出 400
func validUsername(w http.ResponseWriter, name string) bool {
	switch problem := accountname.Problem(name); problem {
	case "":
		return true
	case accountname.ProblemTooShort:
		handler.WriteFieldProblem(w, "username", problem, map[string]any{"min": accountname.MinLen}, "账号太短")
	case accountname.ProblemTooLong:
		handler.WriteFieldProblem(w, "username", problem, map[string]any{"max": accountname.MaxLen}, "账号太长")
	default:
		handler.WriteFieldProblem(w, "username", problem, map[string]any{}, "账号只能用小写字母、数字和 . _ -，以字母或数字开头")
	}
	return false
}

// SetupCodeRequest 给一个本地账号发设定码
type SetupCodeRequest struct {
	UserID int64 `json:"userId"`
	// RevokeNow 必填：true = 怀疑被盗，旧密码当场作废、退出他的全部登录；false = 忘了密码，码用掉之前旧密码照样能登
	RevokeNow *bool `json:"revokeNow"`
}

// IssueSetupCode 给一个本地账号发设定码（没设过密码的、忘了的、怀疑被盗的），以前发的作废
// POST /api/v2/user/setup-code
func (h *UserHandler) IssueSetupCode(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var req SetupCodeRequest
	if !decode(w, r, &req) {
		return
	}
	if req.RevokeNow == nil {
		handler.WriteFieldError(w, "revokeNow", "revokeNow 必填")
		return
	}
	if !h.auditTarget(w, r, req.UserID) {
		return
	}
	code, err := h.opsSvc.IssueSetupCode(r.Context(), operatorOf(r), req.UserID, *req.RevokeNow)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "设定码已发", "data": setupCodeView(code)})
}

// UserIDRequest 只带是哪个用户的请求
type UserIDRequest struct {
	UserID int64 `json:"userId"`
}

// Unlock 解开连续输错的锁定
// POST /api/v2/user/unlock
func (h *UserHandler) Unlock(w http.ResponseWriter, r *http.Request) {
	var req UserIDRequest
	if !decode(w, r, &req) || !h.auditTarget(w, r, req.UserID) {
		return
	}
	if err := h.opsSvc.UnlockUser(r.Context(), operatorOf(r), req.UserID); err != nil {
		writeFailure(w, r, err)
		return
	}
	writeDone(w, "已解锁")
}

// auditTarget 审计「对象」：被改的那个账号（请求体里只有编号）。没填编号、没有这个用户（或是服务账号）时已写出响应并返回 false
func (h *UserHandler) auditTarget(w http.ResponseWriter, r *http.Request, id int64) bool {
	if id <= 0 {
		handler.WriteFieldError(w, "userId", "用户 ID 不能为空")
		return false
	}
	user, err := h.querySvc.GetUserByID(r.Context(), id)
	if err != nil {
		handler.WriteInternalError(w, "查询用户失败", err)
		return false
	}
	if user == nil || !user.IsPerson() {
		writeFailure(w, r, database.ErrUserNotFound)
		return false
	}
	middleware.RecordAuditTarget(r.Context(), "", user.Label())
	return true
}

func writeDone(w http.ResponseWriter, message string) {
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": message})
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求参数无效")
		return false
	}
	return true
}
