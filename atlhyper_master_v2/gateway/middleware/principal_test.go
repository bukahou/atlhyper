package middleware

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/session"
)

// fakeVerifier 按令牌字符串给出用户或错误（核对的细节在 auth/session，这里只测主体怎么解析）
type fakeVerifier struct {
	users map[string]*database.User
	errs  map[string]error
}

func (f *fakeVerifier) VerifyAccessToken(_ context.Context, token string) (*session.Login, error) {
	if err, ok := f.errs[token]; ok {
		return nil, err
	}
	if u, ok := f.users[token]; ok {
		return &session.Login{User: u}, nil
	}
	return nil, session.ErrInvalidToken
}

// resolve 跑一次 Authenticate，返回 handler 里看到的 Principal。
func resolve(t *testing.T, v AccessVerifier, authHeader string) Principal {
	t.Helper()
	var got Principal
	h := Authenticate(v)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = GetPrincipal(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestAuthenticate_NoTokenIsGuest(t *testing.T) {
	p := resolve(t, &fakeVerifier{}, "")
	if !p.IsGuest() || p.Level != RoleMember || p.Rejected != "" {
		t.Errorf("无 token 应为访客 0 级、没有拒绝原因，得到 %+v", p)
	}
}

// 角色以库中当前值为准（核对访问令牌时从库里读出的用户）
func TestAuthenticate_LevelComesFromDatabase(t *testing.T) {
	v := &fakeVerifier{users: map[string]*database.User{"t-alice": {ID: 7, Username: "alice", Role: RoleViewer, Status: 1}}}
	p := resolve(t, v, "Bearer t-alice")
	if p.UserID != 7 || p.Name != "alice" || p.Level != RoleViewer || p.Rejected != "" {
		t.Errorf("应取库中角色 Viewer，得到 %+v", p)
	}
}

// 身份不成立一律退化为访客，并记下原因代码：令牌失效、会话结束、账号停用 → 登录过期；核对不了（库出错）→ 另一个代码（不是身份无效）
func TestAuthenticate_InvalidIdentityDegradesToGuest(t *testing.T) {
	v := &fakeVerifier{errs: map[string]error{
		"t-ended":    session.ErrSessionEnded,
		"t-disabled": session.ErrUserInactive,
		"t-db":       fmt.Errorf("%w: db down", session.ErrUnavailable),
	}}
	cases := []struct {
		name, header, code string
	}{
		{"格式错误", "Token abc", CodeSessionExpired},
		{"不认识的令牌", "Bearer not.a.jwt", CodeSessionExpired},
		{"会话已结束", "Bearer t-ended", CodeSessionExpired},
		{"账号已停用", "Bearer t-disabled", CodeSessionExpired},
		{"查库失败：失败即关", "Bearer t-db", rejectedUnavailable},
	}
	for _, c := range cases {
		p := resolve(t, v, c.header)
		if !p.IsGuest() || p.Level != RoleMember {
			t.Errorf("%s: 应退化为访客，得到 %+v", c.name, p)
		}
		if p.Rejected != c.code {
			t.Errorf("%s: 原因代码 %q，期望 %q", c.name, p.Rejected, c.code)
		}
	}
}

// 受限接口按主体回 401 / 403 / 503，401 带原因代码（页面只按代码判断：login_required 弹登录，session_expired 先换一次令牌）
func TestRequirePermission_Codes(t *testing.T) {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	cases := []struct {
		name       string
		p          Principal
		wantStatus int
		wantCode   string
	}{
		{"没带令牌", Principal{Level: RoleMember}, http.StatusUnauthorized, CodeLoginRequired},
		{"令牌失效", Principal{Level: RoleMember, Rejected: CodeSessionExpired}, http.StatusUnauthorized, CodeSessionExpired},
		{"核对不了", Principal{Level: RoleMember, Rejected: rejectedUnavailable}, http.StatusServiceUnavailable, "internal"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/x", nil).WithContext(WithPrincipal(context.Background(), c.p))
		RequirePermission(PermLogsRead, ok)(rec, req)
		var body struct{ Error, Code string }
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != c.wantStatus || body.Code != c.wantCode || body.Error == "" || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s: %d %+v %q", c.name, rec.Code, body, rec.Header().Get("Content-Type"))
		}
	}
}

// 两个 401 的原因代码在规格的 ViewErrorCode 枚举里（页面的类型由规格生成）
func TestAuthCodes_InSpec(t *testing.T) {
	doc, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	enum := map[string]bool{}
	for _, v := range doc.Components.Schemas["ViewErrorCode"].Value.Enum {
		enum[v.(string)] = true
	}
	for _, code := range []string{CodeLoginRequired, CodeSessionExpired, "internal"} {
		if !enum[code] {
			t.Errorf("%q 不在 ViewErrorCode", code)
		}
	}
}

func TestRequirePermission(t *testing.T) {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	cases := []struct {
		name string
		p    Principal
		perm Permission
		want int
	}{
		{"访客读集群", Principal{Level: RoleMember}, PermClusterRead, http.StatusOK},
		{"访客读日志正文：需登录", Principal{Level: RoleMember}, PermLogsRead, http.StatusUnauthorized},
		{"成员读日志正文：已登录但不够", Principal{UserID: 3, Level: RoleMember}, PermLogsRead, http.StatusForbidden},
		{"Viewer 读日志正文", Principal{UserID: 3, Level: RoleViewer}, PermLogsRead, http.StatusOK},
		{"Viewer 执行操作", Principal{UserID: 3, Level: RoleViewer}, PermClusterOperate, http.StatusForbidden},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/x", nil).WithContext(WithPrincipal(context.Background(), c.p))
		RequirePermission(c.perm, ok)(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: code = %d, want %d", c.name, rec.Code, c.want)
		}
	}
}

// 既有调用方（审计、AI 会话、用户管理）通过这三个函数取身份，语义保持不变。
func TestContextAccessors_ReadPrincipal(t *testing.T) {
	ctx := WithPrincipal(context.Background(), Principal{UserID: 9, Name: "bob", Level: RoleOperator})
	if id, ok := GetUserID(ctx); !ok || id != 9 {
		t.Errorf("GetUserID = %d, %v", id, ok)
	}
	if name, ok := GetActorName(ctx); !ok || name != "bob" {
		t.Errorf("GetUsername = %q, %v", name, ok)
	}
	if role, ok := GetRole(ctx); !ok || role != RoleOperator {
		t.Errorf("GetRole = %d, %v", role, ok)
	}
	if _, ok := GetUserID(WithPrincipal(context.Background(), Principal{})); ok {
		t.Error("访客没有 user id")
	}
}
