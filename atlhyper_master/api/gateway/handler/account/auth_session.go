// 网页登录的会话：刷新与退出两个接口，以及登录成功时写出令牌的共用写法
//
// 刷新令牌只放在 Cookie 里：HttpOnly（页面脚本读不到）、Secure、SameSite=Strict、路径只限刷新与退出两个接口
// （别的请求不带它）；⛔ 不进响应体、不进日志与审计。访问令牌进响应体，页面放在内存里。
//
// 防跨站：Cookie 会被浏览器自动带上，所以这两个接口另外要求自定义请求头 SessionRequestHeader ——
// 跨源请求带自定义头要先预检，而网关没有跨域放行、预检不通过，跨源页面发不出这样的请求；
// 浏览器给了 Sec-Fetch-Site 时还要求是 same-origin（同站不同源的子域名也不行）。
package account

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var sessionLog = logger.Module("Session")

const (
	// SessionCookieName 放刷新令牌的 Cookie
	SessionCookieName = "atlhyper_refresh"
	// SessionCookiePath Cookie 只随刷新与退出两个接口发出
	SessionCookiePath = "/api/v2/auth/session/"
	// SessionRequestHeader 刷新与退出必须带的自定义请求头（值为 SessionRequestHeaderValue；规格里两个接口的 header 参数与它一致）
	SessionRequestHeader      = "X-AtlHyper-Session"
	SessionRequestHeaderValue = "1"
)

// SessionStarter 登录成功后建会话（auth/session.Manager 满足）
type SessionStarter interface {
	Start(ctx context.Context, user *database.User, in session.SignIn) (*session.Tokens, error)
}

// SessionAPI 刷新与退出所需的会话能力（auth/session.Manager 满足）
type SessionAPI interface {
	SessionStarter
	Refresh(ctx context.Context, refreshToken string) (*session.Tokens, error)
	End(ctx context.Context, refreshToken string) (*database.User, error)
}

// SessionData 登录与刷新成功时交给页面的：访问令牌、还能用几秒、是谁
type SessionData struct {
	AccessToken string `json:"accessToken"`
	// ExpiresIn 访问令牌还能用几秒（页面按收到的时刻自己计时，不依赖两边时钟对齐）
	ExpiresIn int        `json:"expiresIn"`
	User      AuthMeUser `json:"user"`
}

// SessionResponse 登录、刷新成功的响应
type SessionResponse struct {
	Message string      `json:"message"`
	Data    SessionData `json:"data"`
}

// SessionEndedFailure 续期换不到：登录已经结束
type SessionEndedFailure struct {
	Error string                `json:"error"`
	Code  handler.ViewErrorCode `json:"code"`
	// SignInAgain 用外部账号登录的，该回那边确认一次了；因为别的结束的不返回
	SignInAgain *SignInAgain `json:"signInAgain,omitempty"`
}

// SignInAgain 要用哪一家重新登录
type SignInAgain struct {
	// Provider 上游名（登录方式的 id）；空 = 原来那一家已经不在了，或说不准是哪一家
	Provider string `json:"provider"`
}

// WriteSession 登录或刷新成功：刷新令牌进 Cookie，访问令牌进响应体
func WriteSession(w http.ResponseWriter, tokens *session.Tokens, message string, now time.Time) {
	handler.WriteJSON(w, http.StatusOK, SessionResponse{Message: message, Data: StoreSession(w, tokens, now)})
}

// StoreSession 刷新令牌写进 Cookie，返回要放进响应体的那一半（响应体另有别的内容时用；要在写响应体之前调）
func StoreSession(w http.ResponseWriter, tokens *session.Tokens, now time.Time) SessionData {
	setRefreshCookie(w, tokens.RefreshToken, tokens.RefreshExpiresAt, now)
	return SessionData{
		AccessToken: tokens.AccessToken,
		ExpiresIn:   int(tokens.AccessTTL / time.Second),
		User:        authMeUser(tokens.User),
	}
}

// StartSessionCookie 外部登录的回调用：建会话、刷新令牌写进 Cookie（回调一律 302，访问令牌由页面随后经刷新接口换）
func StartSessionCookie(sessions SessionStarter, now func() time.Time) func(w http.ResponseWriter, r *http.Request, user *database.User, in session.SignIn) error {
	return func(w http.ResponseWriter, r *http.Request, user *database.User, in session.SignIn) error {
		tokens, err := sessions.Start(r.Context(), user, in)
		if err != nil {
			return err
		}
		setRefreshCookie(w, tokens.RefreshToken, tokens.RefreshExpiresAt, now())
		return nil
	}
}

func setRefreshCookie(w http.ResponseWriter, token string, expires, now time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookieName, Value: token, Path: SessionCookiePath,
		Expires: expires, MaxAge: int(expires.Sub(now) / time.Second),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
}

// ClearSession 清掉浏览器里的登录 Cookie（⛔ 只清登录的：「登录过的设备」的凭据不是登录，退出、改密码都留着）
func ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookieName, Value: "", Path: SessionCookiePath, MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
}

// SessionHandler 刷新与退出
type SessionHandler struct {
	sessions SessionAPI
	now      func() time.Time
}

// NewSessionHandler 创建 SessionHandler
func NewSessionHandler(sessions SessionAPI) *SessionHandler {
	return &SessionHandler{sessions: sessions, now: time.Now}
}

// sameOriginScript 请求来自本站页面的脚本：带了自定义请求头，且浏览器没标成跨源
func sameOriginScript(r *http.Request) bool {
	if r.Header.Get(SessionRequestHeader) != SessionRequestHeaderValue {
		return false
	}
	site := r.Header.Get("Sec-Fetch-Site")
	return site == "" || site == "same-origin"
}

// Refresh 用 Cookie 里的刷新令牌换一对新的
// POST /api/v2/auth/session/refresh
func (h *SessionHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	if !sameOriginScript(r) {
		handler.WriteError(w, http.StatusForbidden, "只接受本站页面发出的请求")
		return
	}
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" {
		// ⛔ 不写清 Cookie 的头：没有可清的，而这个回答可能比别的标签页刚登录上的那个晚到，写了就把新的登录清掉
		handler.WriteViewError(w, http.StatusUnauthorized, handler.CodeSessionExpired, "登录已过期，请重新登录")
		return
	}
	tokens, err := h.sessions.Refresh(r.Context(), cookie.Value)
	switch {
	case errors.Is(err, session.ErrUnavailable):
		sessionLog.Error("刷新登录失败", "err", err)
		handler.WriteViewError(w, http.StatusServiceUnavailable, handler.CodeInternal, "暂时无法续期登录，请稍后重试")
		return
	case errors.Is(err, session.ErrSessionReplaced):
		// ⛔ 不清 Cookie：这一次带的是旧的，浏览器里已经（或马上就）是新的那张，清了就把刚换上的登录踢掉
		handler.WriteViewError(w, http.StatusConflict, handler.CodeSessionReplaced, "登录刚换成新的一条，请再试一次")
		return
	case err != nil:
		ended := SessionEndedFailure{Error: "登录已过期，请重新登录", Code: handler.CodeSessionExpired}
		var refused *session.Refused
		errors.As(err, &refused)
		switch {
		case refused == nil || refused.User == nil: // 不认识的令牌
		case errors.Is(err, session.ErrReconfirm):
			ended.SignInAgain = &SignInAgain{Provider: refused.SignInWith}
			sessionLog.Info("用外部账号登录的，到了要回那边确认一次的时候，这次登录已作废", "user_id", refused.User.ID, "provider", refused.SignInWith)
		case errors.Is(err, session.ErrTokenReused):
			// 用过的刷新令牌又出现：这条登录已整条作废，记一条审计（每次正常续期不记）
			u := refused.User
			middleware.RecordAuditSubject(r.Context(), u.ID, u.LabelInside(), u.Role)
			middleware.RecordAuditTarget(r.Context(), "", u.LabelInside())
			middleware.RecordAuditOutcome(r.Context(), true)
			middleware.KeepAuditRecord(r.Context())
			sessionLog.Warn("刷新令牌被重复使用，这次登录已作废", "user_id", u.ID)
		}
		ClearSession(w)
		handler.WriteJSON(w, http.StatusUnauthorized, ended)
		return
	}
	WriteSession(w, tokens, "已续期", h.now())
}

// Logout 退出登录：作废 Cookie 里那条会话，清掉 Cookie（没有 Cookie 也照样清）。
// 只在确实作废了一条会话时记审计（按需审计的路由）：不带会话的请求不往审计里写行
// POST /api/v2/auth/session/logout
func (h *SessionHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if !sameOriginScript(r) {
		handler.WriteError(w, http.StatusForbidden, "只接受本站页面发出的请求")
		return
	}
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		user, err := h.sessions.End(r.Context(), cookie.Value)
		if err != nil {
			sessionLog.Error("退出登录时作废会话失败", "err", err)
			handler.WriteViewError(w, http.StatusServiceUnavailable, handler.CodeInternal, "暂时无法退出登录，请稍后重试")
			return
		}
		if user != nil {
			middleware.RecordAuditSubject(r.Context(), user.ID, user.LabelInside(), user.Role)
			middleware.RecordAuditTarget(r.Context(), "", user.LabelInside())
			middleware.KeepAuditRecord(r.Context())
		}
	}
	ClearSession(w)
	handler.WriteJSON(w, http.StatusOK, map[string]string{"message": "已退出登录"})
}
