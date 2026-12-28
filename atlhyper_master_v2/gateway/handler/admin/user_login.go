// user_login.go 账号密码登录。

package admin

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/clientip"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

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
	// 第三方账号对密码登录视为不存在（与未知用户名走同一路径）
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
	tokens, err := h.sessions.Start(r.Context(), user, session.SignIn{Method: database.AuthMethodPassword, At: h.now()})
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

// missingUserPasswordHash 账号不存在时拿来核对一次的假哈希（随机口令、与真实哈希同代价）：
// 两种失败的耗时一致，从耗时看不出账号在不在
var missingUserPasswordHash = []byte("$2a$10$hxDJmqFfBY/bRoMIbm8YueGlHDfb9rnBEZmjNMYr4/sBAAkzqgIiK")
