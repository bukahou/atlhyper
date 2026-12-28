package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/auth/oauthtoken"
	"AtlHyper/atlhyper_master_v2/auth/oauthtoken/oauthtokentest"
	"AtlHyper/atlhyper_master_v2/database"
)

// 测试用占位令牌（⛔ 不是真实令牌）
const (
	memberTokenLevel1 = "eyJ.member-level1.placeholder"
	memberTokenLevel3 = "eyJ.member-level3.placeholder"
	memberTokenScope  = "eyJ.member-scope.placeholder"
	memberTokenNone   = "eyJ.member-none.placeholder"
	memberTokenDown   = "eyJ.member-down.placeholder"
)

const (
	testResource    = "https://mcp.example.com/mcp"
	testIssuer      = "https://issuer.example.com"
	testMetadataURL = "https://mcp.example.com/.well-known/oauth-protected-resource/mcp"
)

type fakeMemberAuthenticator struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeMemberAuthenticator) Authenticate(_ context.Context, token string) (oauthtoken.Caller, error) {
	f.mu.Lock()
	f.calls = append(f.calls, token)
	f.mu.Unlock()
	switch token {
	case memberTokenLevel1:
		return oauthtoken.Caller{UserID: 31, Name: "member-one", Level: 1, ClientID: "example-client", Scopes: []string{"read"}, ExpiresAt: time.Now().Add(time.Hour)}, nil
	case memberTokenLevel3:
		return oauthtoken.Caller{UserID: 33, Name: "member-admin", Level: 3, ClientID: "example-client", Scopes: []string{"read"}, ExpiresAt: time.Now().Add(time.Hour)}, nil
	case memberTokenScope:
		return oauthtoken.Caller{}, oauthtoken.ErrInsufficientScope
	case memberTokenNone:
		return oauthtoken.Caller{}, oauthtoken.ErrNoMember
	case memberTokenDown:
		return oauthtoken.Caller{}, errors.New("jwks unreachable: secret-internal-detail")
	}
	return oauthtoken.Caller{}, oauthtoken.ErrInvalidToken
}

func (f *fakeMemberAuthenticator) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func withOAuth(members MemberAuthenticator) func(*Config) {
	return func(cfg *Config) {
		cfg.OAuth = &OAuthConfig{Resource: testResource, AuthorizationServer: testIssuer, Authenticator: members}
		cfg.Levels = []int{0, 1, 2, 3}
	}
}

// rawPost 不经 MCP 客户端直接打一次入口（看状态码与头）
func rawPost(t *testing.T, url, authorization string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func get(t *testing.T, url string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

// 资源元数据：带路径的规范位置与根路径都给同一份；resource 逐字是配置的资源地址
func TestOAuth_ResourceMetadata(t *testing.T) {
	h := newHarness(t, withOAuth(&fakeMemberAuthenticator{}))
	root := strings.TrimSuffix(h.url, "/mcp")
	for _, path := range []string{"/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-protected-resource"} {
		resp, body := get(t, root+path)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s 状态码 = %d", path, resp.StatusCode)
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
			t.Errorf("%s 应允许跨源读取，实际 %q", path, got)
		}
		var meta map[string]any
		if err := json.Unmarshal(body, &meta); err != nil {
			t.Fatalf("%s 不是 JSON: %s", path, body)
		}
		want := map[string]any{
			"resource":                 testResource,
			"authorization_servers":    []any{testIssuer},
			"scopes_supported":         []any{"read"},
			"bearer_methods_supported": []any{"header"},
			"resource_name":            "AtlHyper",
		}
		for key, value := range want {
			gotJSON, _ := json.Marshal(meta[key])
			wantJSON, _ := json.Marshal(value)
			if string(gotJSON) != string(wantJSON) {
				t.Errorf("%s 的 %s = %s, want %s", path, key, gotJSON, wantJSON)
			}
		}
		if len(meta) != len(want) {
			t.Errorf("%s 多出字段: %s", path, body)
		}
	}
	for _, path := range []string{"/.well-known/oauth-protected-resource/other", "/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource/mcp/"} {
		if resp, _ := get(t, root+path); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s 应 404，实际 %d", path, resp.StatusCode)
		}
	}
	req, _ := http.NewRequest(http.MethodPost, root+"/.well-known/oauth-protected-resource/mcp", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST 元数据应 405，实际 %d", resp.StatusCode)
	}
}

// 没配 OAuth：不提供元数据，401 不带 WWW-Authenticate（与原来一样）
func TestOAuth_DisabledKeepsBehavior(t *testing.T) {
	h := newHarness(t, nil)
	root := strings.TrimSuffix(h.url, "/mcp")
	if resp, _ := get(t, root+"/.well-known/oauth-protected-resource/mcp"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("没配 OAuth 时元数据应 404，实际 %d", resp.StatusCode)
	}
	for _, authorization := range []string{"", "Bearer atlp_placeholder-unknown-not-real", "Bearer eyJ.not-a-member.placeholder"} {
		resp, _ := rawPost(t, h.url, authorization)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%q: 状态码 = %d, want 401", authorization, resp.StatusCode)
		}
		if got := resp.Header.Values("WWW-Authenticate"); len(got) != 0 {
			t.Errorf("%q: 没配 OAuth 时不应带 WWW-Authenticate，实际 %q", authorization, got)
		}
	}
}

// 401 / 403 按 RFC 6750 §3 与 RFC 9728 §5.1 回：没带令牌不带 error；无效带 invalid_token；范围不够 403 带 insufficient_scope；
// 没有成员 403 不带质询；暂时无法校验 500 且不带内部原因
func TestOAuth_Challenges(t *testing.T) {
	members := &fakeMemberAuthenticator{}
	h := newHarness(t, withOAuth(members))
	plain := `Bearer resource_metadata="` + testMetadataURL + `", scope="read"`
	cases := []struct {
		name          string
		authorization string
		status        int
		challenge     string
	}{
		{"没带令牌", "", http.StatusUnauthorized, plain},
		{"不是 Bearer", "Basic dXNlcjpwYXNz", http.StatusUnauthorized, plain},
		{"授权服务器签的令牌无效", "Bearer eyJ.invalid.placeholder", http.StatusUnauthorized, `Bearer error="invalid_token", resource_metadata="` + testMetadataURL + `", scope="read"`},
		{"服务账号令牌无效", "Bearer atlp_placeholder-unknown-not-real", http.StatusUnauthorized, `Bearer error="invalid_token", resource_metadata="` + testMetadataURL + `", scope="read"`},
		{"范围不够", "Bearer " + memberTokenScope, http.StatusForbidden, `Bearer error="insufficient_scope", resource_metadata="` + testMetadataURL + `", scope="read"`},
		{"没有成员", "Bearer " + memberTokenNone, http.StatusForbidden, ""},
		{"暂时无法校验", "Bearer " + memberTokenDown, http.StatusInternalServerError, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp, body := rawPost(t, h.url, c.authorization)
			if resp.StatusCode != c.status {
				t.Errorf("状态码 = %d, want %d（%s）", resp.StatusCode, c.status, body)
			}
			got := resp.Header.Values("WWW-Authenticate")
			if c.challenge == "" && len(got) != 0 {
				t.Errorf("不应带 WWW-Authenticate，实际 %q", got)
			}
			if c.challenge != "" && (len(got) != 1 || got[0] != c.challenge) {
				t.Errorf("WWW-Authenticate = %q\nwant %q", got, c.challenge)
			}
			if strings.Contains(body, "secret-internal-detail") {
				t.Errorf("响应里出现了内部错误原文: %s", body)
			}
		})
	}
	// 服务账号令牌不交给授权服务器签的令牌的校验
	for _, token := range members.seen() {
		if strings.HasPrefix(token, "atlp_") {
			t.Errorf("服务账号令牌被交给了成员校验: %s", token)
		}
	}
}

// 成员凭授权服务器签的令牌：工具清单按成员当前等级；审计记成这个成员（人），经由写客户端
func TestOAuth_MemberCallsTools(t *testing.T) {
	h := newHarness(t, withOAuth(&fakeMemberAuthenticator{}))
	one := h.mustConnect(t, memberTokenLevel1)
	if got, want := toolNames(t, one), []string{"big", "boom", "clusters", "detail", "status"}; !slices.Equal(got, want) {
		t.Errorf("1 级成员看到 %v, want %v", got, want)
	}
	admin := h.mustConnect(t, memberTokenLevel3)
	if got, want := toolNames(t, admin), []string{"big", "boom", "clusters", "detail", "status"}; !slices.Equal(got, want) {
		t.Errorf("3 级成员看到 %v, want %v", got, want)
	}

	callTool(t, one, "detail", map[string]any{"query": "q"})
	entries := h.audit.all()
	if len(entries) != 1 {
		t.Fatalf("审计 %d 条, want 1", len(entries))
	}
	entry := entries[0]
	if entry.UserID != 31 || entry.Username != "member-one" || entry.Role != 1 || !entry.Success || entry.Source != auditSource {
		t.Errorf("成员调用的审计 = %+v", entry)
	}
	if !strings.Contains(entry.RequestBody, `"via":"oauth:example-client"`) || strings.Contains(entry.RequestBody, `"via":"token:`) {
		t.Errorf("审计的经由应是客户端: %s", entry.RequestBody)
	}
	if strings.Contains(entry.RequestBody, "eyJ") || strings.Contains(entry.UserAgent, "eyJ") {
		t.Errorf("审计里出现了令牌: %+v", entry)
	}
}

// 开了 OAuth 时服务账号令牌照旧：能连、按服务账号的等级看工具、审计记成服务账号
func TestOAuth_ServiceAccountTokenUnchanged(t *testing.T) {
	members := &fakeMemberAuthenticator{}
	h := newHarness(t, withOAuth(members))
	session := h.mustConnect(t, tokenLevel0)
	if got, want := toolNames(t, session), []string{"big", "boom", "clusters", "status"}; !slices.Equal(got, want) {
		t.Errorf("0 级服务账号看到 %v, want %v", got, want)
	}
	callTool(t, session, "status", map[string]any{})
	entries := h.audit.all()
	if len(entries) != 1 || entries[0].UserID != 7 || entries[0].Username != "svc-zero" || !strings.Contains(entries[0].RequestBody, `"via":"token:`) {
		t.Errorf("服务账号调用的审计 = %+v", entries)
	}
	if got := members.seen(); len(got) != 0 {
		t.Errorf("服务账号令牌不应交给成员校验: %v", got)
	}
}

// 配置不全在创建时就失败
func TestOAuth_RequiresConfig(t *testing.T) {
	base := func(oauth *OAuthConfig) Config {
		reg := toolkit.NewRegistry()
		tb, err := toolbase.NewToolBase(reg, &auditRecorder{}, toolbase.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return Config{Tools: reg, Base: tb, Authenticator: &fakeAuthenticator{}, Clusters: &fakeClusters{},
			Audit: &auditRecorder{}, Allowed: testAllowed, Levels: []int{0}, OAuth: oauth}
	}
	if _, err := newServer(base(&OAuthConfig{Resource: testResource, AuthorizationServer: testIssuer, Authenticator: &fakeMemberAuthenticator{}}), nil); err != nil {
		t.Fatalf("阳性对照: %v", err)
	}
	for name, oauth := range map[string]*OAuthConfig{
		"缺校验器":   {Resource: testResource, AuthorizationServer: testIssuer},
		"缺资源地址":  {AuthorizationServer: testIssuer, Authenticator: &fakeMemberAuthenticator{}},
		"资源地址不对": {Resource: "mcp.example.com/mcp", AuthorizationServer: testIssuer, Authenticator: &fakeMemberAuthenticator{}},
		"缺授权服务器": {Resource: testResource, Authenticator: &fakeMemberAuthenticator{}},
	} {
		if _, err := newServer(base(oauth), nil); err == nil {
			t.Errorf("%s 应失败", name)
		}
	}
}

// 端到端：真的校验器 + 本地授权服务器替身签的令牌，经 MCP 客户端连上；签给别的资源的令牌 401
func TestOAuth_EndToEndWithSignedToken(t *testing.T) {
	as := oauthtokentest.Start(t)
	accounts := &memberAccounts{users: map[int64]*database.User{
		51: {ID: 51, DisplayName: "Member", Upstream: "example", Role: 1, Status: database.UserStatusActive, Kind: database.UserKindSocial},
	}}
	verifier, err := oauthtoken.NewAuthenticator(oauthtoken.Config{
		Issuer: oauthtokentest.Issuer, JWKSURL: as.JWKSURL, Resource: oauthtokentest.Resource, RequiredScope: ScopeRead,
	}, accounts)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(cfg *Config) {
		cfg.OAuth = &OAuthConfig{Resource: oauthtokentest.Resource, AuthorizationServer: oauthtokentest.Issuer, Authenticator: verifier}
		cfg.Levels = []int{0, 1, 2, 3}
	})

	session := h.mustConnect(t, as.Token())
	if got := toolNames(t, session); !slices.Contains(got, "detail") {
		t.Errorf("1 级成员应看到 detail: %v", got)
	}
	callTool(t, session, "status", map[string]any{})
	if entries := h.audit.all(); len(entries) != 1 || entries[0].UserID != 51 || entries[0].Username != "Member (example)" {
		t.Errorf("审计应记成成员: %+v", entries)
	}

	other := as.Token(func(d *oauthtokentest.Draft) { d.Claims["aud"] = oauthtokentest.Resource + "/" })
	resp, _ := rawPost(t, h.url, "Bearer "+other)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(resp.Header.Get("WWW-Authenticate"), `error="invalid_token"`) {
		t.Errorf("签给别的资源的令牌应 401 invalid_token：%d %q", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}
}

// memberAccounts 端到端用：占位签发方 + 占位主体 → 51 号成员
type memberAccounts struct{ users map[int64]*database.User }

func (m *memberAccounts) FindUserIDByIdentity(_ context.Context, issuer, subject string) (int64, bool, error) {
	if issuer == oauthtokentest.Issuer && subject == oauthtokentest.Subject {
		return 51, true, nil
	}
	return 0, false, nil
}

func (m *memberAccounts) GetUserByID(_ context.Context, id int64) (*database.User, error) {
	return m.users[id], nil
}
