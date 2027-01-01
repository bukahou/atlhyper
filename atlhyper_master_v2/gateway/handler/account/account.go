package account

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/shared/clientip"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// Rules 页面照着说的几个数
type Rules = localaccounts.Rules

// LocalAccounts 本人的几条路（auth/localaccounts.LocalAccounts 满足）
type LocalAccounts interface {
	SignIn(ctx context.Context, username, password string, client localaccounts.Client) (*localaccounts.SignedIn, error)
	AcceptSetupCode(ctx context.Context, username, code, password string, client localaccounts.Client) (*localaccounts.PasswordSet, error)
	// 凭寄到邮箱的验证码设密码的两步
	MailPasswordCode(ctx context.Context, email string, language wording.Language, client localaccounts.Client) error
	SetPasswordByCode(ctx context.Context, email, code, password string, client localaccounts.Client) (*localaccounts.PasswordSet, error)
	// FindListed 名单上这个邮箱是哪个本地账号；没有返回 (nil, nil)
	FindListed(ctx context.Context, email string) (*database.User, error)
	OwnSettings
	ConfirmPassword(ctx context.Context, login localaccounts.Login, password string, client localaccounts.Client) (*session.Tokens, error)
	// FindByLoginName 登录时填的名字对得上哪个本地账号；对不上返回 (nil, nil)
	FindByLoginName(ctx context.Context, name string) (*database.User, error)
	Rules() Rules
}

// OwnSettings 登录着的人改自己的账号
type OwnSettings interface {
	// OwnAccount 他能改哪几样
	OwnAccount(ctx context.Context, user *database.User) (localaccounts.OwnAccount, error)
	MailOwnPasswordCode(ctx context.Context, userID int64, language wording.Language, client localaccounts.Client) error
	ChangePassword(ctx context.Context, userID int64, proof localaccounts.PasswordProof, next string, client localaccounts.Client) (*localaccounts.PasswordChanged, error)
	Rename(ctx context.Context, userID int64, name string) error
	MailOwnEmailCode(ctx context.Context, login localaccounts.Login, email string, language wording.Language, client localaccounts.Client) error
	AddOwnEmail(ctx context.Context, login localaccounts.Login, email, code string) (was string, err error)
	// CanMailCode 现在能不能寄验证码
	CanMailCode(ctx context.Context) (bool, error)
}

// Handler 本人的账号
type Handler struct {
	accounts LocalAccounts
	// clientIPHeader 见 clientip.FromRequest
	clientIPHeader string
	now            func() time.Time
}

// NewAccountHandler 创建 Handler
func NewAccountHandler(accounts LocalAccounts, clientIPHeader string) *Handler {
	return &Handler{accounts: accounts, clientIPHeader: clientIPHeader, now: time.Now}
}

func (h *Handler) client(r *http.Request) localaccounts.Client {
	return localaccounts.Client{Address: clientip.FromRequest(r, h.clientIPHeader), Device: heldDevice(r)}
}

// LoginRequest 登录请求
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// Login 账号密码登录
// POST /api/v2/user/login
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Username == "" || req.Password == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "用户名和密码不能为空")
		return
	}
	signedIn, err := h.accounts.SignIn(r.Context(), req.Username, req.Password, h.client(r))
	h.auditByName(r.Context(), req.Username)
	if err != nil {
		WriteFailure(r.Context(), w, err, SigningIn, h.accounts.Rules())
		return
	}
	storeDevice(w, signedIn.Device)
	handler.WriteSession(w, signedIn.Tokens, "登录成功", h.now())
}

// SetupRequest 凭注册链接里的设定码设密码
type SetupRequest struct {
	Username string `json:"username"`
	Code     string `json:"code"`
	Password string `json:"password"`
}

// PasswordSetResponse 密码已经设好。data 为 null = 这台设备没登录上，要用新密码登录
type PasswordSetResponse struct {
	Message string               `json:"message"`
	Data    *handler.SessionData `json:"data"`
	// SessionsKept 密码已经换好了，但以前的登录没退出成、可能还能用：再退出一次别处的登录（会连外部程序一起断）
	SessionsKept bool `json:"sessionsKept"`
	// ProgramsKept 连着的外部程序可能没断干净：密码已经换好了，再断开一次全部程序就行
	ProgramsKept bool `json:"programsKept"`
}

// AcceptSetupCode 凭管理员转交的设定码设密码，设好就登录进来
// POST /api/v2/auth/setup
func (h *Handler) AcceptSetupCode(w http.ResponseWriter, r *http.Request) {
	var req SetupRequest
	if !decode(w, r, &req) {
		return
	}
	set, err := h.accounts.AcceptSetupCode(r.Context(), req.Username, req.Code, req.Password, h.client(r))
	h.auditByName(r.Context(), req.Username)
	if err != nil {
		WriteFailure(r.Context(), w, err, SigningIn, h.accounts.Rules())
		return
	}
	h.writePasswordSet(w, set)
}

func (h *Handler) writePasswordSet(w http.ResponseWriter, set *localaccounts.PasswordSet) {
	resp := PasswordSetResponse{Message: "密码已设好", SessionsKept: set.SessionsKept, ProgramsKept: set.ProgramsKept}
	if set.SignedIn != nil {
		storeDevice(w, set.SignedIn.Device)
		data := handler.StoreSession(w, set.SignedIn.Tokens, h.now())
		resp.Data = &data
	}
	handler.WriteJSON(w, http.StatusOK, resp)
}

// ConfirmRequest 再交一次密码
type ConfirmRequest struct {
	Password string `json:"password"`
}

// Confirm 确认是本人：再交一次密码，这台的登录换成新的一条
// POST /api/v2/auth/session/confirm
func (h *Handler) Confirm(w http.ResponseWriter, r *http.Request) {
	var req ConfirmRequest
	if !decode(w, r, &req) {
		return
	}
	p, ok := passwordOwner(w, r)
	if !ok {
		return
	}
	tokens, err := h.accounts.ConfirmPassword(r.Context(), localaccounts.Login{UserID: p.UserID, SessionID: p.SessionID}, req.Password, h.client(r))
	if err != nil {
		WriteFailure(r.Context(), w, err, SignedIn, h.accounts.Rules())
		return
	}
	handler.WriteSession(w, tokens, "已确认是本人", h.now())
}

// RulesView 登录与密码的几个数，页面照着说
type RulesView struct {
	MinPasswordLength int `json:"minPasswordLength"`
	MaxPasswordLength int `json:"maxPasswordLength"`
	SetupCodeHours    int `json:"setupCodeHours"`
	LockThreshold     int `json:"lockThreshold"`
	MaxLockMinutes    int `json:"maxLockMinutes"`
	// CanMailCode 现在能不能往邮箱寄验证码（发信设置里配没配发件服务器）；CodeDigits 码几位、CodeMinutes 管几分钟、CodeResendSeconds 隔几秒才能再寄
	CanMailCode       bool `json:"canMailCode"`
	CodeDigits        int  `json:"codeDigits"`
	CodeMinutes       int  `json:"codeMinutes"`
	CodeResendSeconds int  `json:"codeResendSeconds"`
}

// GetRules 登录与密码的规则（不用登录：设密码的页面也要）
// GET /api/v2/auth/account-rules
func (h *Handler) GetRules(w http.ResponseWriter, r *http.Request) {
	rules := h.accounts.Rules()
	canMail, err := h.accounts.CanMailCode(r.Context())
	if err != nil {
		handler.WriteInternalError(w, "读取登录的规则失败", err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "获取成功", "data": RulesView{
		MinPasswordLength: rules.MinPasswordLength, MaxPasswordLength: rules.MaxPasswordLength,
		SetupCodeHours: int(rules.SetupCodeTTL / time.Hour), LockThreshold: rules.LockThreshold, MaxLockMinutes: minutes(rules.MaxLockout),
		CanMailCode: canMail, CodeDigits: rules.CodeDigits, CodeMinutes: minutes(rules.CodeTTL), CodeResendSeconds: seconds(rules.CodeResend),
	}})
}

// auditByName 请求本身的主体是访客：填的名字对得上哪个账号，成功与失败都记到这个人名下、对象也是他；
// 对不上的什么都不记 —— 那可能是误填的密码
func (h *Handler) auditByName(ctx context.Context, name string) {
	user, err := h.accounts.FindByLoginName(ctx, name)
	auditPerson(ctx, user, err)
}

func auditPerson(ctx context.Context, user *database.User, err error) {
	if err != nil {
		log.WarnContext(ctx, "审计要的账号没读出来", "err", err)
		return
	}
	if user != nil {
		middleware.RecordAuditSubject(ctx, user.ID, user.LabelInside(), user.Role)
		middleware.RecordAuditTarget(ctx, "", user.LabelInside())
	}
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求参数无效")
		return false
	}
	return true
}
