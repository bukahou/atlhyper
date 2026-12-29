// atlhyper_master_v2/gateway/handler/admin/user.go
// 成员管理：名单。能不能做由 service 判（operations/user*.go），出错怎么回答在 account.WriteFailure。
// 加成员、改邮箱见 user_roster.go，给注册链接与解锁见 user_setup_code.go，改等级、启停、删除见 user_account_change.go
package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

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
	UsableAdmins(ctx context.Context) ([]int64, error)
	LockedOutExternals(ctx context.Context) (map[int64]database.ExternalLockout, error)
	LocalAccountStates(ctx context.Context, users []*database.User) (map[int64]localaccounts.AccountState, error)
}

type UserOps interface {
	AddMembers(ctx context.Context, by model.Operator, emails []string, role int) ([]model.MemberAdded, error)
	ChangeMemberEmail(ctx context.Context, by model.Operator, userID int64, email string) error
	GivesSetupCodes(ctx context.Context) (bool, error)
	IssueSetupCode(ctx context.Context, by model.Operator, userID int64) (*localaccounts.SetupCode, error)
	ChangeUserRole(ctx context.Context, by model.Operator, userID int64, role int) error
	ChangeUserStatus(ctx context.Context, by model.Operator, userID int64, status int) error
	UnlockUser(ctx context.Context, by model.Operator, userID int64) error
	DeleteUser(ctx context.Context, by model.Operator, userID int64) error
	EndMemberLogins(ctx context.Context, by model.Operator, userID int64) (*model.EndedLogins, error)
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

// UserDTO 成员名单上的一行
type UserDTO struct {
	ID int64 `json:"id"`
	// Name 怎么称呼（现成的，页面直接用）；没有名字的只有编号
	Name string `json:"name"`
	// Username 账号名；多半没有，为空串
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	// Email 名单上的邮箱；有名单之前建的账号可以没有，为空串
	Email  string `json:"email"`
	Role   int    `json:"role"`
	Status int    `json:"status"` // 1=Active, 0=Disabled
	// CreatedAt 什么时候加进名单的（UTC RFC 3339）
	CreatedAt string `json:"createdAt"`
	// AddedBy 谁加的（当时怎么称呼）；不知道的不返回
	AddedBy string `json:"addedBy,omitempty"`
	// RegisteredAt 什么时候注册的（UTC RFC 3339）；还没注册不返回
	RegisteredAt string `json:"registeredAt,omitempty"`
	// Kind 注册过的怎么登录：local = 口令，social = 外部账号；还没注册的都是 local
	Kind string `json:"kind"`
	// Upstream 用外部账号登录的，经哪个上游；别的不返回
	Upstream string `json:"upstream,omitempty"`
	// SignInIssue 他登录上有一件要留意的；没有不返回
	SignInIssue model.SignInIssue `json:"signInIssue,omitempty"`
	// LastLoginAt 最近一次登录（UTC RFC 3339）；没登录过不返回
	LastLoginAt string `json:"lastLoginAt,omitempty"`
	// LastActiveAdmin 另外没有进得来的管理员了：对他删除、禁用、降级都会被拒绝（409）
	LastActiveAdmin bool `json:"lastActiveAdmin"`
	// LockedUntil 连续输错锁到什么时候（UTC RFC 3339）；没锁不返回
	LockedUntil string `json:"lockedUntil,omitempty"`
	// Actions 现在看列表的人能对这一行做哪几件
	Actions []model.MemberAction `json:"actions"`
}

// userListResponse 成员名单
type userListResponse struct {
	Message string    `json:"message"`
	Data    []UserDTO `json:"data"`
	// OnlyExternalAdmins 进得来的管理员都用外部账号登录：外部登录一旦用不了，就没有人进得来管理
	OnlyExternalAdmins bool `json:"onlyExternalAdmins"`
	// AssignableRoles 加成员时可以给的等级，DefaultRole 默认给的，MaxPerAdd 一次最多加几个
	AssignableRoles []int `json:"assignableRoles"`
	DefaultRole     int   `json:"defaultRole"`
	MaxPerAdd       int   `json:"maxPerAdd"`
}

// List 成员名单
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
	admins, err := h.querySvc.UsableAdmins(r.Context())
	if err != nil {
		handler.WriteInternalError(w, "获取用户列表失败", err)
		return
	}
	lockedOut, err := h.querySvc.LockedOutExternals(r.Context())
	if err != nil {
		handler.WriteInternalError(w, "获取用户列表失败", err)
		return
	}
	givesCodes, err := h.opsSvc.GivesSetupCodes(r.Context())
	if err != nil {
		handler.WriteInternalError(w, "获取用户列表失败", err)
		return
	}
	operator := operatorOf(r).UserID
	result := make([]UserDTO, 0, len(users))
	for _, u := range users {
		dto := UserDTO{
			ID: u.ID, Name: u.FriendlyLabel(), Username: u.Username, DisplayName: u.DisplayName, Email: u.Email,
			Role: u.Role, Status: u.Status, Kind: u.Kind, Upstream: u.Upstream, AddedBy: u.AddedBy,
			CreatedAt: u.CreatedAt.UTC().Format(time.RFC3339), RegisteredAt: stampOf(u.RegisteredAt), LastLoginAt: stampOf(u.LastLoginAt),
			LastActiveAdmin: isActiveAdmin(u) && !slices.ContainsFunc(admins, func(id int64) bool { return id != u.ID }),
		}
		until := states[u.ID].LockedUntil
		if !until.IsZero() {
			dto.LockedUntil = until.UTC().Format(time.RFC3339)
		}
		dto.SignInIssue = signInIssueOf(u, lockedOut[u.ID])
		dto.Actions = memberActions(u, operator, dto.LastActiveAdmin, !until.IsZero(), givesCodes)
		result = append(result, dto)
	}
	handler.WriteJSON(w, http.StatusOK, userListResponse{Message: "获取成功", Data: result, OnlyExternalAdmins: onlyExternal(users, admins),
		AssignableRoles: model.MemberRoles(), DefaultRole: model.DefaultMemberRole, MaxPerAdd: model.MaxMembersPerAdd})
}

func signInIssueOf(u *database.User, lockout database.ExternalLockout) model.SignInIssue {
	switch {
	case lockout == database.LockoutProviderRemoved:
		return model.ProviderRemoved
	case lockout == database.LockoutEmailChanged:
		return model.EmailChangedUpstream
	case u.EmailUnconfirmed():
		return model.EmailUnconfirmed
	}
	return ""
}

// stampOf 没有为空串
func stampOf(at *time.Time) string {
	if at == nil {
		return ""
	}
	return at.UTC().Format(time.RFC3339)
}

// memberActions operator 能对这一行做哪几件；givesCodes 现在给不给注册链接。只为页面显不显示；真正拦住的在 service/operations 与改库的语句里
func memberActions(u *database.User, operator int64, lastAdmin, locked, givesCodes bool) []model.MemberAction {
	self, active, registered := u.ID == operator, u.Status == database.UserStatusActive, u.RegisteredAt != nil
	resettable := !self && u.Role != database.UserRoleAdmin
	out := []model.MemberAction{}
	for _, a := range []struct {
		action model.MemberAction
		can    bool
	}{
		{model.MemberChangeRole, !lastAdmin},
		{model.MemberDisable, active && !self && !lastAdmin},
		{model.MemberEnable, !active},
		{model.MemberChangeEmail, resettable},
		{model.MemberReregister, resettable && registered && u.Email != ""},
		{model.MemberEndLogins, active && registered && !self},
		{model.MemberUnlock, locked},
		{model.MemberDelete, !self && !lastAdmin},
		{model.MemberSetupCode, givesCodes && active && localaccounts.RefuseSetupCode(operator, u) == ""},
	} {
		if a.can {
			out = append(out, a.action)
		}
	}
	return out
}

// isActiveAdmin 只为在列表里标出动不得的那个；真正拦住的是改库的语句
func isActiveAdmin(u *database.User) bool {
	return u.Role == middleware.RoleAdmin && u.Status == database.UserStatusActive
}

// onlyExternal 进得来的管理员（admins）都用外部账号登录
func onlyExternal(users []*database.User, admins []int64) bool {
	return len(admins) > 0 && !slices.ContainsFunc(users, func(u *database.User) bool {
		return u.Kind != database.UserKindSocial && slices.Contains(admins, u.ID)
	})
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
	middleware.RecordAuditTarget(r.Context(), "", user.ManagedLabel())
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
