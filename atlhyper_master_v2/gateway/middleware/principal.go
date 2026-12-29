// atlhyper_master_v2/gateway/middleware/principal.go
// 请求主体解析与权限检查
//
// 所有请求统一经过 Authenticate：
//   - 无 token → 访客（0 级）
//   - 访问令牌有效 → 会话模块按会话编号读一次库（会话与用户联表），核对会话没作废、没到期，取当前角色
//     （提升 / 降级 / 停用 / 退出即时生效）
//   - 身份不成立（格式错 / 签名错 / 已过期 / 会话已结束 / 账号停用或删除）→ 退化为访客，记下原因代码；
//     库出错核对不了时另记一个代码（不是身份无效）
//
// 不拒绝请求本身：0 级接口照常可用；受限接口由 RequirePermission 按主体返回 401 / 403 / 503。
package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/common/logger"
)

var authLog = logger.Module("Auth")

// 认证失败的原因代码（与规格 ViewErrorCode 枚举里的同名取值一致）：页面只按它判断，⛔ 不看文字
const (
	// CodeLoginRequired 没带令牌：要登录
	CodeLoginRequired = "login_required"
	// CodeSessionExpired 带了令牌但身份不成立（过期、退出、作废、停用）：页面先换一次令牌，换不到就回到访客
	CodeSessionExpired = "session_expired"
	// rejectedUnavailable 库出错，核对不了（Principal.Rejected 用；响应回 503 + internal）
	rejectedUnavailable = "unavailable"
	codeInternal        = "internal"
)

// Principal 本次请求的主体
type Principal struct {
	UserID int64 // 0 = 未识别出用户（访客）
	// Name 怎么称呼这个人（database.User.LabelInside）：审计与只有页面用的「谁」。⛔ 没有名字的人是邮箱：不发到外面、不给模型
	Name string
	// OutsideName 同上，没有名字的写编号（database.User.Label）：会给到通知、模型与外部程序的（方案、调查、认作新的平时是谁做的）
	OutsideName string
	Level       int // 角色等级，访客为 RoleMember(0)
	// Kind 哪一种账号（database.UserKind*），Upstream 第三方账号经哪个上游登录；访客都为空
	Kind, Upstream string
	// SessionID 这次请求凭的是哪一条登录，AuthenticatedAt 它是什么时候认证的（零值 = 不知道）。都取自库里，⛔ 不取自请求
	SessionID       string
	AuthenticatedAt time.Time
	// Rejected 带了令牌但身份不成立时的原因代码（CodeSessionExpired；核对不了时为内部值），没带令牌为空
	Rejected string
}

// IsGuest 未识别出用户
func (p Principal) IsGuest() bool { return p.UserID == 0 }

// AccessVerifier 访问令牌 → 当前的登录（auth/session.Manager 满足）；错误见 session.Err*
type AccessVerifier interface {
	VerifyAccessToken(ctx context.Context, token string) (*session.Login, error)
}

type principalKey struct{}

// WithPrincipal 把主体放入 context
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// GetPrincipal 取主体；未经过 Authenticate 时视为访客
func GetPrincipal(ctx context.Context) Principal {
	if p, ok := ctx.Value(principalKey{}).(Principal); ok {
		return p
	}
	return Principal{Level: RoleMember}
}

// Authenticate 解析请求主体并注入 context
func Authenticate(verifier AccessVerifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := resolvePrincipal(r.Context(), verifier, r.Header.Get("Authorization"))
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}

// PrincipalNow 现在再认一次发请求的是谁（Authenticate 认人在读请求体之前，那之后登录可能已经被作废）
func PrincipalNow(r *http.Request, verifier AccessVerifier) Principal {
	return resolvePrincipal(r.Context(), verifier, r.Header.Get("Authorization"))
}

func resolvePrincipal(ctx context.Context, verifier AccessVerifier, authHeader string) Principal {
	if authHeader == "" {
		return Principal{Level: RoleMember}
	}
	expired := Principal{Level: RoleMember, Rejected: CodeSessionExpired}
	token, found := strings.CutPrefix(authHeader, "Bearer ")
	if !found || token == "" {
		return expired
	}
	login, err := verifier.VerifyAccessToken(ctx, token)
	switch {
	case errors.Is(err, session.ErrUnavailable):
		authLog.Error("核对登录失败，按访客处理", "err", err)
		return Principal{Level: RoleMember, Rejected: rejectedUnavailable}
	case err != nil:
		return expired
	}
	u := login.User
	return Principal{UserID: u.ID, Name: u.LabelInside(), OutsideName: u.Label(), Level: u.Role, Kind: u.Kind, Upstream: u.Upstream, SessionID: login.SessionID, AuthenticatedAt: login.AuthenticatedAt}
}

// RequirePermission 检查当前主体是否拥有权限
// 访客 → 401（没带令牌 login_required；令牌失效 session_expired）；核对不了 → 503；已登录但不够 → 403
func RequirePermission(perm Permission, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := GetPrincipal(r.Context())
		if Allowed(p.Level, perm) {
			next(w, r)
			return
		}
		if !p.IsGuest() {
			writeAuthError(w, http.StatusForbidden, "", "权限不足")
			return
		}
		WriteSignInRequired(w, p)
	}
}

// WriteSignInRequired 没登录、登录失效、暂时核对不了，各写各的回答；p 是访客
func WriteSignInRequired(w http.ResponseWriter, p Principal) {
	switch p.Rejected {
	case "":
		writeAuthError(w, http.StatusUnauthorized, CodeLoginRequired, "未登录，请先登录")
	case rejectedUnavailable:
		writeAuthError(w, http.StatusServiceUnavailable, codeInternal, "暂时无法验证身份，请稍后重试")
	default:
		writeAuthError(w, http.StatusUnauthorized, CodeSessionExpired, "登录已过期，请重新登录")
	}
}

// RequireSignedIn 要登录、不看等级：只碰本人自己的账号的接口（改自己的密码、确认是本人、自己连着的外部程序）
func RequireSignedIn(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p := GetPrincipal(r.Context()); p.IsGuest() {
			WriteSignInRequired(w, p)
			return
		}
		next(w, r)
	}
}

// authError 与 handler.ViewError 同一形状（中间件不引用 handler 包）
type authError struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

func writeAuthError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(authError{Error: message, Code: code})
}

// GetUserID 从 context 获取用户 ID（访客返回 false）
func GetUserID(ctx context.Context) (int64, bool) {
	p := GetPrincipal(ctx)
	return p.UserID, !p.IsGuest()
}

// GetActorName 从 context 取怎么称呼这个人（访客返回 false）
func GetActorName(ctx context.Context) (string, bool) {
	p := GetPrincipal(ctx)
	return p.Name, !p.IsGuest()
}

// GetRole 从 context 获取角色等级（访客返回 RoleMember, false）
func GetRole(ctx context.Context) (int, bool) {
	p := GetPrincipal(ctx)
	return p.Level, !p.IsGuest()
}
