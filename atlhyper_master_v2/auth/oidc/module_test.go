package oidc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/oidcrp"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/common/logger"
	"AtlHyper/common/logger/loggertest"
)

func testModule(acc *memAccounts) *Module {
	return NewModule(Config{
		Issuer:      testIssuer,
		DisplayName: "Akasha",
		NewUserRole: 0,
		Accounts:    acc,
		StartSession: func(w http.ResponseWriter, _ *http.Request, user *database.User) error {
			http.SetCookie(w, &http.Cookie{Name: "session-test", Value: "for-" + user.Username})
			return nil
		},
	})
}

// fragment 解析 302 目标里 # 之后的参数
func fragment(t *testing.T, location string) url.Values {
	t.Helper()
	if !strings.HasPrefix(location, webCallbackPath+"#") {
		t.Fatalf("应跳到前端回调页并用片段传参，得到 %q", location)
	}
	v, err := url.ParseQuery(strings.TrimPrefix(location, webCallbackPath+"#"))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// 登录成功：会话建在 Cookie 里（回调这一跳就写上），地址里不带任何令牌；页面到回调页后用刷新接口换访问令牌
func TestOnAuthenticated_StartsSessionWithoutTokenInURL(t *testing.T) {
	m := testModule(newMemAccounts())
	req := httptest.NewRequest(http.MethodGet, "/api/v2/auth/oidc/callback", nil)
	rec := httptest.NewRecorder()
	to, err := m.onAuthenticated(rec, req, oidcrp.Result{
		Identity: oidcrp.Identity{Subject: "sub-1", PreferredUsername: "alice"},
		Next:     "/observe/logs",
	})
	if err != nil {
		t.Fatal(err)
	}
	f := fragment(t, to)
	if f.Get("ok") != "1" || f.Get("next") != "/observe/logs" || f.Get("token") != "" || len(f) != 2 {
		t.Errorf("片段只有 ok 与 next：%v", f)
	}
	if c := rec.Result().Cookies(); len(c) != 1 || c[0].Value != "for-alice" {
		t.Errorf("会话应写在这一跳的 Cookie 里：%v", c)
	}
}

// 建会话失败：交给 oidcrp 按 application 处理（不把内部原因带进页面），不写 Cookie
func TestOnAuthenticated_SessionFailure(t *testing.T) {
	m := testModule(newMemAccounts())
	m.cfg.StartSession = func(http.ResponseWriter, *http.Request, *database.User) error { return errors.New("db down") }
	if _, err := m.onAuthenticated(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/cb", nil), oidcrp.Result{Identity: oidcrp.Identity{Subject: "sub-1"}}); err == nil {
		t.Error("建会话失败应返回错误")
	}
}

// next 在这里再校验一次（开放重定向多验一次没有坏处）
func TestOnAuthenticated_UnsafeNextDropped(t *testing.T) {
	assertNextDropped(t, "//evil.example.com")
}

func assertNextDropped(t *testing.T, next string) {
	t.Helper()
	m := testModule(newMemAccounts())
	req := httptest.NewRequest(http.MethodGet, "/cb", nil)
	to, _ := m.onAuthenticated(httptest.NewRecorder(), req, oidcrp.Result{
		Identity: oidcrp.Identity{Subject: "sub-1"}, Next: next,
	})
	if got := fragment(t, to).Get("next"); got != "" {
		t.Errorf("不安全的 next %q 应丢弃，得到 %q", next, got)
	}
}

func TestOnAuthenticated_DisabledMapsToReason(t *testing.T) {
	acc := newMemAccounts()
	m := testModule(acc)
	req := httptest.NewRequest(http.MethodGet, "/cb", nil)
	first, _ := m.onAuthenticated(httptest.NewRecorder(), req, oidcrp.Result{Identity: oidcrp.Identity{Subject: "sub-1"}})
	_ = first
	for _, u := range acc.users {
		u.Status = 0
	}
	to, err := m.onAuthenticated(httptest.NewRecorder(), req, oidcrp.Result{Identity: oidcrp.Identity{Subject: "sub-1"}})
	if err != nil {
		t.Fatal(err)
	}
	f := fragment(t, to)
	if f.Get("error") != "disabled" || f.Get("ok") != "" {
		t.Errorf("禁用账号应得 error=disabled、不算登录成功：%v", f)
	}
}

// 原因码按白名单透传，其余一律归为 application，不把任意文案带进页面
func TestOnError_WhitelistsReason(t *testing.T) {
	m := testModule(newMemAccounts())
	for reason, want := range map[string]string{
		oidcrp.ReasonCancelled: "cancelled",
		oidcrp.ReasonState:     "state",
		oidcrp.ReasonUpstream:  "upstream",
		"<script>":             "application",
	} {
		rec := httptest.NewRecorder()
		m.onError(rec, httptest.NewRequest(http.MethodGet, "/cb", nil), reason, "")
		if rec.Code != http.StatusFound {
			t.Fatalf("code = %d", rec.Code)
		}
		if got := fragment(t, rec.Header().Get("Location")).Get("error"); got != want {
			t.Errorf("reason %q → %q, want %q", reason, got, want)
		}
	}
}

func TestProviders(t *testing.T) {
	var nilModule *Module
	for _, c := range []struct {
		m    *Module
		want int
	}{{nilModule, 0}, {testModule(newMemAccounts()), 1}} {
		rec := httptest.NewRecorder()
		c.m.Providers(rec, httptest.NewRequest(http.MethodGet, "/api/v2/auth/providers", nil))
		var body struct {
			Data []struct {
				ID          string `json:"id"`
				DisplayName string `json:"displayName"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Data) != c.want {
			t.Errorf("providers = %+v, want %d 项", body.Data, c.want)
		}
		if c.want == 1 && (body.Data[0].ID != "oidc" || body.Data[0].DisplayName != "Akasha") {
			t.Errorf("provider = %+v", body.Data[0])
		}
	}
}

type fakeFlow struct{ started int }

func (f *fakeFlow) Start(w http.ResponseWriter, _ *http.Request) {
	f.started++
	w.WriteHeader(http.StatusFound)
}
func (f *fakeFlow) Callback(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusFound) }

// issuer 不可达不阻塞启动：首次使用时初始化，失败送回 upstream，过了重试间隔再试
func TestStart_LazyInitWithRetry(t *testing.T) {
	m := testModule(newMemAccounts())
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }
	calls := 0
	flow := &fakeFlow{}
	m.newFlow = func(context.Context) (flowHandler, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("issuer down")
		}
		return flow, nil
	}

	start := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		m.Start(rec, httptest.NewRequest(http.MethodGet, "/api/v2/auth/oidc/start", nil))
		return rec
	}

	rec := start()
	if got := fragment(t, rec.Header().Get("Location")).Get("error"); got != "upstream" {
		t.Errorf("初始化失败应送回 upstream，得到 %q", got)
	}
	start() // 重试间隔内：不应再次尝试
	if calls != 1 {
		t.Errorf("重试间隔内不应重复初始化，calls=%d", calls)
	}

	now = now.Add(retryInterval + time.Second)
	start()
	if calls != 2 || flow.started != 1 {
		t.Errorf("过了间隔应重试并成功：calls=%d started=%d", calls, flow.started)
	}
	start()
	if calls != 2 || flow.started != 2 {
		t.Errorf("成功后不再初始化：calls=%d started=%d", calls, flow.started)
	}
}

// 登录成功时把是谁交给网关（审计用）
func TestOnAuthenticated_ReportsLogin(t *testing.T) {
	m := testModule(newMemAccounts())
	var gotName string
	m.cfg.OnLogin = func(_ context.Context, _ int64, username string, _ int) { gotName = username }
	req := httptest.NewRequest(http.MethodGet, "/cb", nil)
	if _, err := m.onAuthenticated(httptest.NewRecorder(), req, oidcrp.Result{Identity: oidcrp.Identity{Subject: "sub-1", PreferredUsername: "alice"}}); err != nil {
		t.Fatal(err)
	}
	if gotName == "" {
		t.Error("登录成功应交出用户名")
	}
}

// 登录成功的日志：导出的那一份只带用户编号，⛔ 不带登录名与角色；本地日志照写登录名
func TestOnAuthenticated_LoginLogExportsUserIDOnly(t *testing.T) {
	exported, local := loggertest.CaptureExport(t)
	m := testModule(newMemAccounts())
	req := httptest.NewRequest(http.MethodGet, "/cb", nil)
	if _, err := m.onAuthenticated(httptest.NewRecorder(), req, oidcrp.Result{Identity: oidcrp.Identity{Subject: "sub-1", PreferredUsername: "user-a"}}); err != nil {
		t.Fatal(err)
	}
	rec, ok := exported.Find("OIDC 登录成功")
	if !ok {
		t.Fatal("登录成功应记一条日志")
	}
	if rec.Attrs["user_id"] != "1" {
		t.Errorf("导出的应带用户编号：%v", rec.Attrs)
	}
	for _, k := range []string{logger.KeyUsername, logger.KeyUserRole, "username", "role"} {
		if v, ok := rec.Attrs[k]; ok {
			t.Errorf("导出的不该带 %s=%q", k, v)
		}
	}
	for k, v := range rec.Attrs {
		if strings.Contains(v, "user-a") {
			t.Errorf("导出的 %s 带着登录名：%q", k, v)
		}
	}
	if !strings.Contains(local.String(), "username=user-a") {
		t.Errorf("本地日志照写登录名：%q", local.String())
	}
}
