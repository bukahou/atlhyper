package atlhyper_master_v2

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/atlhyper_master_v2/gateway/handler/admin"
)

// webTab 一个浏览器：访问令牌在内存里，刷新令牌与设备凭据在 Cookie 里（标着 Secure，测试走 http，所以自己存自己带）
type webTab struct {
	r       *externalLoginRig
	access  string
	refresh string
	device  string
	// from 从哪个地址来（MASTER_GATEWAY_CLIENT_IP_HEADER 指的那个头）
	from string
}

type answer struct {
	t      *testing.T
	status int
	header http.Header
	raw    string
}

func (a answer) into(v any) answer {
	a.t.Helper()
	if err := json.Unmarshal([]byte(a.raw), v); err != nil {
		a.t.Fatalf("%d %s：%v", a.status, a.raw, err)
	}
	return a
}

func (a answer) code() string {
	var body struct{ Code string }
	_ = json.Unmarshal([]byte(a.raw), &body)
	return body.Code
}

// want 状态码与原因代码（成功时写空串）
func (a answer) want(what string, status int, code string) answer {
	a.t.Helper()
	if a.status != status || a.code() != code {
		a.t.Fatalf("%s：%d %s，应为 %d %s", what, a.status, a.raw, status, code)
	}
	return a
}

func (r *externalLoginRig) tab() *webTab { return &webTab{r: r, from: "203.0.113.7"} }

// post 带着这个浏览器有的令牌与 Cookie 发请求；登录成功的回答里换了什么就跟着换
func (w *webTab) post(path string, body any) answer {
	w.r.t.Helper()
	raw, _ := json.Marshal(body)
	return w.send(http.MethodPost, path, string(raw))
}

func (w *webTab) send(method, path, body string) answer {
	w.r.t.Helper()
	req, _ := http.NewRequest(method, w.r.base+path, strings.NewReader(body))
	if w.access != "" {
		req.Header.Set("Authorization", "Bearer "+w.access)
	}
	if w.from != "" {
		req.Header.Set(clientIPHeaderForTest, w.from)
	}
	if w.device != "" {
		req.AddCookie(&http.Cookie{Name: account.DeviceCookieName, Value: w.device})
	}
	if strings.HasPrefix(path, handler.SessionCookiePath) {
		req.Header.Set(handler.SessionRequestHeader, handler.SessionRequestHeaderValue)
		req.AddCookie(&http.Cookie{Name: handler.SessionCookieName, Value: w.refresh})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		w.r.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	for _, c := range resp.Cookies() {
		switch c.Name {
		case handler.SessionCookieName:
			w.refresh = c.Value
		case account.DeviceCookieName:
			if !c.HttpOnly || !c.Secure || c.Path != "/" || c.SameSite != http.SameSiteLaxMode || c.MaxAge < 86400 {
				w.r.t.Errorf("设备凭据的 Cookie %+v", c)
			}
			w.device = c.Value
		}
	}
	if checkedAgainstSpec(path, resp.StatusCode) {
		contract.AssertValid(w.r.t, method, path, resp.StatusCode, raw)
	}
	var session handler.SessionResponse
	if json.Unmarshal(raw, &session) == nil && session.Data.AccessToken != "" {
		w.access = session.Data.AccessToken
	}
	return answer{t: w.r.t, status: resp.StatusCode, header: resp.Header, raw: string(raw)}
}

// checkedAgainstSpec 登录与自己的账号、成员这两组接口，每个回答都与规格对一遍；路径里带编号与参数的、外部登录的回跳不对，
// 成员那一组没登录时的 401 是权限中间件统一给的，规格里不逐个写
func checkedAgainstSpec(path string, status int) bool {
	switch {
	case strings.ContainsAny(strings.TrimPrefix(path, "/api/v2/"), "0123456789?") || strings.Contains(path, "/federation/"):
		return false
	case strings.HasPrefix(path, "/api/v2/user/"):
		return status != http.StatusUnauthorized
	}
	return strings.HasPrefix(path, "/api/v2/auth/")
}

const clientIPHeaderForTest = "CF-Connecting-IP"

func (w *webTab) login(username, password string) answer {
	return w.post("/api/v2/user/login", account.LoginRequest{Username: username, Password: password})
}

// me 这个浏览器现在是谁（访客为空串）
func (w *webTab) me() string {
	var body struct{ Data handler.AuthMeResponse }
	w.send(http.MethodGet, "/api/v2/auth/me", "").into(&body)
	if body.Data.User == nil {
		return ""
	}
	return body.Data.User.Name
}

func (w *webTab) members() map[string]admin.UserDTO {
	w.r.t.Helper()
	var body struct{ Data []admin.UserDTO }
	w.send(http.MethodGet, "/api/v2/user/list", "").want("成员列表", 200, "").into(&body)
	out := map[string]admin.UserDTO{}
	for _, u := range body.Data {
		out[u.Name] = u
	}
	return out
}

// setPassword 本人打开管理员转交的地址，设口令
func (w *webTab) setPassword(code *admin.SetupCodeView, password string) answer {
	w.r.t.Helper()
	link, err := url.Parse(code.Link)
	if err != nil || link.Path != "/set-password" || !strings.HasPrefix(code.Link, w.r.base+"/set-password#") {
		w.r.t.Fatalf("地址 %s", code.Link)
	}
	v, _ := url.ParseQuery(link.EscapedFragment())
	return w.post("/api/v2/auth/setup", account.SetupRequest{Username: v.Get("username"), Code: v.Get("code"), Password: password})
}

// sendAs 同 send，浏览器标明是从哪里发出来的（Sec-Fetch-Site），返回状态码
func (w *webTab) sendAs(site, path, body string) int {
	w.r.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, w.r.base+path, strings.NewReader(body))
	if site != "" {
		req.Header.Set("Sec-Fetch-Site", site)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		w.r.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}
