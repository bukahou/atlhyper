package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/store/database"
)

var sessionTestNow = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// fakeSessions 按 Cookie 里的刷新令牌给结果（会话规则本身在 auth/session 里测）
type fakeSessions struct {
	refresh map[string]*session.Tokens
	refuse  map[string]error
	ended   []string
	endUser *database.User
	calls   int
}

func (f *fakeSessions) Start(context.Context, *database.User, session.SignIn) (*session.Tokens, error) {
	return nil, errors.New("not used")
}

func (f *fakeSessions) Refresh(_ context.Context, token string) (*session.Tokens, error) {
	f.calls++
	if err, ok := f.refuse[token]; ok {
		return nil, err
	}
	if t, ok := f.refresh[token]; ok {
		return t, nil
	}
	return nil, &session.Refused{Err: session.ErrInvalidToken}
}

func (f *fakeSessions) End(_ context.Context, token string) (*database.User, error) {
	f.ended = append(f.ended, token)
	return f.endUser, nil
}

var alice = &database.User{ID: 7, Username: "alice", DisplayName: "Alice", Role: 1, Status: 1, Kind: database.UserKindLocal}

func newSessionFixture() *fakeSessions {
	return &fakeSessions{
		refresh: map[string]*session.Tokens{"atlr_old-placeholder": {
			AccessToken: "access-placeholder-not-a-real-jwt", AccessTTL: 15 * time.Minute,
			RefreshToken: "atlr_new-placeholder", RefreshExpiresAt: sessionTestNow.Add(7 * 24 * time.Hour), User: alice,
		}},
		refuse: map[string]error{
			"atlr_down-placeholder":    fmt.Errorf("%w: db", session.ErrUnavailable),
			"atlr_reused-placeholder":  &session.Refused{Err: session.ErrTokenReused, User: alice},
			"atlr_weekly-placeholder":  &session.Refused{Err: session.ErrReconfirm, User: alice, SignInWith: "corp"},
			"atlr_gone-placeholder":    &session.Refused{Err: session.ErrReconfirm, User: alice},
			"atlr_swapped-placeholder": &session.Refused{Err: session.ErrSessionReplaced, User: alice},
		},
	}
}

func sessionRequest(path, cookie string, headers map[string]string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
	}
	req.Header.Set(SessionRequestHeader, "1")
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
			continue
		}
		req.Header.Set(k, v)
	}
	return req
}

func refreshCookieOf(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookieName {
			return c
		}
	}
	t.Fatalf("响应里没有 %s 这个 Cookie：%v", SessionCookieName, rec.Header().Values("Set-Cookie"))
	return nil
}

// 刷新：新的刷新令牌只进 Cookie（HttpOnly、Secure、SameSite=Strict、路径只限刷新与退出），访问令牌进响应体
func TestSessionRefresh_RotatesCookieAndReturnsAccessToken(t *testing.T) {
	fs := newSessionFixture()
	h := NewSessionHandler(fs)
	h.now = func() time.Time { return sessionTestNow }
	rec := httptest.NewRecorder()
	h.Refresh(rec, sessionRequest("/api/v2/auth/session/refresh", "atlr_old-placeholder", map[string]string{"Sec-Fetch-Site": "same-origin"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodPost, "/api/v2/auth/session/refresh", http.StatusOK, rec.Body.Bytes())
	var body SessionResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Data.AccessToken != "access-placeholder-not-a-real-jwt" || body.Data.ExpiresIn != 900 || body.Data.User.Username != "alice" {
		t.Errorf("响应体 %+v", body)
	}
	c := refreshCookieOf(t, rec)
	if c.Value != "atlr_new-placeholder" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != SessionCookiePath || c.MaxAge != 7*24*3600 {
		t.Errorf("Cookie 的属性 %+v", c)
	}
	if strings.Contains(rec.Body.String(), "atlr_") {
		t.Error("刷新令牌不能出现在响应体里")
	}
	for name, values := range rec.Header() {
		if name != "Set-Cookie" && strings.Contains(strings.Join(values, ","), "atlr_") {
			t.Errorf("刷新令牌出现在响应头 %s 里", name)
		}
	}
}

// 防跨站：Cookie 会自动带上，所以另外要求自定义请求头（跨源请求带它要先预检，而预检不放行这个头）；
// 浏览器标了不是同源（Sec-Fetch-Site）的一律拒绝。拒绝时不碰会话
func TestSessionRefresh_CrossSiteRejected(t *testing.T) {
	for name, headers := range map[string]map[string]string{
		"没有自定义头":   {SessionRequestHeader: ""},
		"自定义头的值不对": {SessionRequestHeader: "yes"},
		"跨站":       {"Sec-Fetch-Site": "cross-site"},
		"同站不同源":    {"Sec-Fetch-Site": "same-site"},
	} {
		fs := newSessionFixture()
		h := NewSessionHandler(fs)
		for _, call := range []http.HandlerFunc{h.Refresh, h.Logout} {
			rec := httptest.NewRecorder()
			call(rec, sessionRequest("/api/v2/auth/session/refresh", "atlr_old-placeholder", headers))
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s：%d", name, rec.Code)
			}
		}
		if fs.calls != 0 || len(fs.ended) != 0 {
			t.Errorf("%s：被拒的请求不能动会话", name)
		}
	}
}

// 令牌被拒：401 + session_expired，并清掉 Cookie；没有 Cookie：同样 401，不写清 Cookie 的头（回答晚到时会清掉别的标签页刚登录上的）；
// 库出错：503，不清 Cookie（不是身份无效）
func TestSessionRefresh_Failures(t *testing.T) {
	cases := []struct {
		name, cookie string
		status       int
		code         string
		cleared      bool
	}{
		{"没有 Cookie", "", http.StatusUnauthorized, "session_expired", false},
		{"不认识的令牌", "atlr_unknown-placeholder", http.StatusUnauthorized, "session_expired", true},
		{"重用", "atlr_reused-placeholder", http.StatusUnauthorized, "session_expired", true},
		{"库出错", "atlr_down-placeholder", http.StatusServiceUnavailable, "internal", false},
	}
	for _, c := range cases {
		h := NewSessionHandler(newSessionFixture())
		rec := httptest.NewRecorder()
		h.Refresh(rec, sessionRequest("/api/v2/auth/session/refresh", c.cookie, nil))
		var body handler.ViewError
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != c.status || string(body.Code) != c.code {
			t.Errorf("%s：%d %+v", c.name, rec.Code, body)
		}
		contract.AssertResponse(t, http.MethodPost, "/api/v2/auth/session/refresh", c.status, rec.Body.Bytes(), "signInAgain", "signInAgain.provider")
		cleared := false
		for _, ck := range rec.Result().Cookies() {
			cleared = cleared || (ck.Name == SessionCookieName && ck.MaxAge < 0 && ck.Path == SessionCookiePath)
		}
		if cleared != c.cleared {
			t.Errorf("%s：清 Cookie = %v", c.name, cleared)
		}
	}
}

// 该回上游那边确认一次了：说得出用哪一家重新登录，那一家不在了时为空；别的原因结束的不带这一项
func TestSessionRefresh_SaysWhereToSignInAgain(t *testing.T) {
	for cookie, want := range map[string]string{
		"atlr_weekly-placeholder": `"signInAgain":{"provider":"corp"}`, "atlr_gone-placeholder": `"signInAgain":{"provider":""}`,
		"atlr_reused-placeholder": "", "atlr_unknown-placeholder": "",
	} {
		rec := httptest.NewRecorder()
		NewSessionHandler(newSessionFixture()).Refresh(rec, sessionRequest("/api/v2/auth/session/refresh", cookie, nil))
		contract.AssertValid(t, http.MethodPost, "/api/v2/auth/session/refresh", http.StatusUnauthorized, rec.Body.Bytes())
		if body := rec.Body.String(); rec.Code != http.StatusUnauthorized || !strings.Contains(body, want) || strings.Contains(body, "signInAgain") != (want != "") {
			t.Errorf("%s：%d %s", cookie, rec.Code, body)
		}
		if c := refreshCookieOf(t, rec); c.MaxAge >= 0 {
			t.Errorf("%s：Cookie 应清掉", cookie)
		}
	}
}

// 退出：作废 Cookie 里那条会话并清掉 Cookie；没有 Cookie 也照样清（幂等）
func TestSessionLogout(t *testing.T) {
	fs := newSessionFixture()
	fs.endUser = alice
	h := NewSessionHandler(fs)
	for _, cookie := range []string{"atlr_old-placeholder", ""} {
		rec := httptest.NewRecorder()
		h.Logout(rec, sessionRequest("/api/v2/auth/session/logout", cookie, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%q：%d", cookie, rec.Code)
		}
		contract.AssertResponse(t, http.MethodPost, "/api/v2/auth/session/logout", http.StatusOK, rec.Body.Bytes())
		if c := refreshCookieOf(t, rec); c.MaxAge >= 0 || c.Value != "" {
			t.Errorf("%q：Cookie 应清掉 %+v", cookie, c)
		}
	}
	if len(fs.ended) != 1 || fs.ended[0] != "atlr_old-placeholder" {
		t.Errorf("只有带 Cookie 的那次作废会话：%v", fs.ended)
	}
}

// 刚换掉的那条登录的刷新令牌：让页面稍等再续一次，⛔ 不清 Cookie —— 浏览器里已经是新的那张，清了就把刚换上的登录踢掉
func TestSessionRefresh_ReplacedKeepsCookie(t *testing.T) {
	rec := httptest.NewRecorder()
	NewSessionHandler(newSessionFixture()).Refresh(rec, sessionRequest("/api/v2/auth/session/refresh", "atlr_swapped-placeholder", nil))
	contract.AssertResponse(t, http.MethodPost, "/api/v2/auth/session/refresh", http.StatusConflict, rec.Body.Bytes())
	var body handler.ViewError
	if _ = json.Unmarshal(rec.Body.Bytes(), &body); rec.Code != http.StatusConflict || body.Code != handler.CodeSessionReplaced {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if set := rec.Header().Values("Set-Cookie"); len(set) != 0 {
		t.Errorf("不该动 Cookie：%v", set)
	}
}
