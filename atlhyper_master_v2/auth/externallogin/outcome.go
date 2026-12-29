package externallogin

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/bukahou/akasha/pkg/idp/federation"

	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/clientip"
)

// webCallbackPath 页面的回调页：成没成、原因码、登录后回到哪都放在地址的片段里（片段不发往服务器、不进访问日志）；⛔ 不带令牌
const webCallbackPath = "/auth/callback"

// registeredWithKey 地址片段里另带的一项：这个邮箱当时用哪一家注册的（上游名），原因是 ReasonRegisteredWithExternal 时给
const registeredWithKey = "registeredWith"

// succeeded 上游核对过、账号没有停用（第一次来的已经占住名单里的一行）：邮箱还和名单对得上的，建我们自己的登录会话，
// 刷新令牌写进这一跳的 Cookie；对不上的不给会话（listed.go）
func (m *ExternalLogin) succeeded(w http.ResponseWriter, r *http.Request, s federation.UpstreamSignIn) {
	ctx := r.Context()
	user, err := m.cfg.Users.GetUserByID(ctx, accountID(s.User.ID))
	if err != nil || user == nil {
		log.ErrorContext(ctx, "外部登录核对过了，读不出账号", "provider", s.Upstream, "err", err)
		redirectFailed(w, r, federation.ReasonInternal, s.Next)
		return
	}
	user.Upstream = s.Upstream
	if reason, audited := m.recheckEmail(ctx, user, s); reason != "" {
		if reason == ReasonEmailChanged { // 告诉他这次用的是哪个邮箱（不是名单上的那个）
			m.tellWhichAccount(w, &database.User{DisplayName: s.Identity.Name, Email: s.Identity.Email, Upstream: s.Upstream})
		}
		m.cfg.Recorder.Refused(ctx, user, audited)
		redirectFailed(w, r, reason, s.Next)
		return
	}
	cookies := heldCookies{http.Header{}}
	switch err := m.cfg.StartSession(cookies, r, user, session.SignIn{Method: database.AuthMethodOIDC, Upstream: s.Upstream, At: s.At}); {
	case errors.Is(err, session.ErrUserInactive): // 核对之后、建会话之前恰好被停用
		redirectFailed(w, r, federation.ReasonBanned, s.Next)
		return
	case err != nil:
		log.ErrorContext(ctx, "外部登录建会话失败", "user_id", user.ID, "err", err)
		redirectFailed(w, r, federation.ReasonInternal, s.Next)
		return
	}
	if !m.stillHis(ctx, user.ID, s.Identity) {
		redirectFailed(w, r, federation.ReasonState, s.Next) // 「请再登录一次」：那时按清掉之后的名单说
		return
	}
	cookies.release(w)
	if err := m.cfg.Accounts.RecordSignIn(ctx, user.ID, s.Upstream, clientip.FromRequest(r, m.cfg.ClientIPHeader)); err != nil {
		log.WarnContext(ctx, "更新最近登录信息失败", "user_id", user.ID, "err", err)
	}
	log.InfoContext(ctx, "外部登录成功", "user_id", user.ID, "provider", s.Upstream, "created", s.Created)
	m.cfg.Recorder.SignedIn(ctx, user)
	v := url.Values{"ok": {"1"}}
	if s.Next != "" { // 内核只交回本站的路径
		v.Set("next", s.Next)
	}
	redirectToPage(w, r, v)
}

// failed 没成功：带原因码回页面，页面按码说明（⛔ 不带文字）。原因内核已经按严重程度记过日志
func (m *ExternalLogin) failed(w http.ResponseWriter, r *http.Request, f federation.UpstreamFailure) {
	reason, fragment, v := f.Reason, url.Values{}, visitOf(r.Context())
	if reason == federation.ReasonNotAdmitted && v.refused != nil {
		var registeredWith string
		if reason, registeredWith = v.refusal(); registeredWith != "" {
			fragment.Set(registeredWithKey, registeredWith)
		}
	}
	if f.Reason == federation.ReasonNotAdmitted && v.newcomer != nil {
		log.InfoContext(r.Context(), "第一次用外部账号来的人没让进来", "provider", f.Provider, "reason", reason)
		m.tellWhichAccount(w, &database.User{DisplayName: v.newcomer.Name, Email: v.newcomer.Email, Upstream: f.Provider})
	}
	m.cfg.Recorder.Refused(r.Context(), nil, reason)
	redirectFailedWith(w, r, fragment, reason, f.Next)
}

// redirectFailed next 还拿得到时一起带回去：再试一次仍回到原来的页面
func redirectFailed(w http.ResponseWriter, r *http.Request, reason, next string) {
	redirectFailedWith(w, r, url.Values{}, reason, next)
}

func redirectFailedWith(w http.ResponseWriter, r *http.Request, v url.Values, reason, next string) {
	v.Set("error", reason)
	if next != "" {
		v.Set("next", next)
	}
	redirectToPage(w, r, v)
}

func redirectToPage(w http.ResponseWriter, r *http.Request, fragment url.Values) {
	http.Redirect(w, r, webCallbackPath+"#"+fragment.Encode(), http.StatusFound)
}

// errorPages 内核自己应答的两种：不认识的上游名、出发时服务器出错
type errorPages struct{}

var _ federation.Pages = errorPages{}

func (errorPages) UnknownProvider(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "没有这种外部登录方式"})
}

func (errorPages) ServerError(w http.ResponseWriter, r *http.Request, _ string) {
	redirectFailed(w, r, federation.ReasonInternal, "")
}
