package atlhyper_master_v2

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/conformance"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/common/logger/loggertest"
)

var (
	aliceUpstream = conformance.TestUser{Key: "sub-alice", Email: "alice@example.com", Name: "Alice", Picture: "https://img.example.com/alice.png"}
	bobUpstream   = conformance.TestUser{Key: "sub-bob", Email: "bob@example.org", Name: "Bob"}
)

// 批准过的人登录：点按钮 → 上游 → 回来，建出会话，回到点按钮之前的页面；会话记着认证时刻与上游，审计记着是谁
func TestExternalLogin_SignIn(t *testing.T) {
	r := newExternalLoginRig(t)
	r.member(aliceUpstream, 0)
	r.waitAvailable(true)
	b := r.newBrowser()
	authorize := b.begin("/incidents?state=open")
	if got, want := authorize.Query().Get("redirect_uri"), r.base+"/api/v2/auth/federation/google/callback"; got != want {
		t.Errorf("交给上游的回调地址 %q，want %q", got, want)
	}
	started := time.Now().Add(-time.Second)
	l := b.finish(b.callbackAs(authorize, aliceUpstream))
	if l.Get("next") != "/incidents?state=open" || len(l.Values) != 2 {
		t.Errorf("落在 %v", l.Values)
	}
	access, me := r.me(l)
	if me.Level != 0 || me.User == nil || me.User.Role != 0 || me.User.Name != "Alice (google)" || me.User.Username != "" || me.User.Email != "alice@example.com" {
		t.Fatalf("登录之后 %+v %+v", me, me.User)
	}
	if code := r.getJSON("/api/v2/user/list", access, nil); code != http.StatusForbidden {
		t.Errorf("0 级不能管用户：%d", code)
	}

	u, err := r.db.SocialAccount.GetByID(context.Background(), me.User.ID)
	if err != nil || u == nil || u.InternalID == "" || !u.EmailVerified || u.AvatarURL != aliceUpstream.Picture || u.Upstream != "google" {
		t.Errorf("存下的账号 %+v %v", u, err)
	}
	var at, upstream, method string
	if err := r.db.Conn.QueryRow(`SELECT authenticated_at, upstream, method FROM auth_sessions WHERE user_id = ?`, me.User.ID).Scan(&at, &upstream, &method); err != nil {
		t.Fatal(err)
	}
	if when, err := time.Parse(time.RFC3339, at); err != nil || when.Before(started.Truncate(time.Second)) || when.After(time.Now()) || upstream != "google" || method != "oidc" {
		t.Errorf("会话记着 %q %q %q", at, upstream, method)
	}
	if logs := r.audits(1); len(logs) != 1 || !logs[0].Success || logs[0].UserID != me.User.ID || logs[0].Username != "Alice (google)" || logs[0].Action != "login" || logs[0].Path != "/api/v2/auth/federation/google/callback" {
		t.Errorf("审计 %+v", logs)
	}

	// 再来一次还是同一个账号；上游改了名字跟着改
	renamed := aliceUpstream
	renamed.Name = "Alice Liddell"
	if _, again := r.me(r.newBrowser().signIn(renamed, "")); again.User.ID != me.User.ID || again.User.Name != "Alice Liddell (google)" {
		t.Errorf("再登录 %+v", again.User)
	}
	if n := len(r.people()); n != 1 {
		t.Errorf("建出了 %d 个账号", n)
	}
}

// 没成功的几种：各带自己的原因码回页面，不建会话；审计记失败
func TestExternalLogin_Failures(t *testing.T) {
	r := newExternalLoginRig(t, func(c *config.AppConfig) {
		c.OIDC.AllowedEmails, c.OIDC.AllowedDomains = config.EmailList{"dana@example.net"}, config.DomainList{"example.com"}
	})
	r.member(aliceUpstream, 0)
	r.waitAvailable(true)
	want := func(what string, l landing, reason, next string) {
		t.Helper()
		if l.Get("error") != reason || l.Get("next") != next || l.Get("ok") != "" || l.refresh != "" {
			t.Errorf("%s：%v（会话 %q），want %s、next %q", what, l.Values, l.refresh, reason, next)
		}
	}

	b := r.newBrowser()
	state := b.begin("/slo").Query().Get("state")
	callback := r.base + "/api/v2/auth/federation/google/callback?"
	want("在上游点了取消", b.finish(callback+url.Values{"error": {"access_denied"}, "state": {state}}.Encode()), "cancelled", "/slo")
	state = b.begin("/slo").Query().Get("state")
	want("上游自己出错", b.finish(callback+url.Values{"error": {"server_error"}, "state": {state}}.Encode()), "upstream", "/slo")
	want("别的网站打开的取消", r.newBrowser().finish(callback+"error=access_denied&state=made-up"), "state", "")

	used := b.callbackAs(b.begin("/"), aliceUpstream)
	_, me := r.me(b.finish(used))
	want("旧的回调地址再打开一次", b.finish(used), "state", "")
	want("别人拿到回调地址", r.newBrowser().finish(b.callbackAs(b.begin("/"), aliceUpstream)), "state", "")

	want("名单外的邮箱", r.newBrowser().signIn(bobUpstream, "/slo"), "not_admitted", "/slo")
	if people := r.people(); len(people) != 1 {
		t.Errorf("名单外的人也建了号：%d 个", len(people))
	}

	if err := r.db.User.ChangeStatus(context.Background(), me.User.ID, database.UserStatusDisabled); err != nil {
		t.Fatal(err)
	}
	want("停用之后", r.newBrowser().signIn(aliceUpstream, "/slo"), "banned", "/slo")

	failed := 0
	for _, entry := range r.audits(8) {
		if !entry.Success && entry.Action == "login" && entry.UserID == 0 {
			failed++
		}
	}
	if failed != 7 {
		t.Errorf("审计里有 %d 次失败的登录，want 7", failed)
	}
	if code := r.getJSON("/api/v2/auth/federation/nobody/start", "", nil); code != http.StatusNotFound {
		t.Errorf("不认识的上游名：%d", code)
	}
}

// 登录之后只回本站的页面
func TestExternalLogin_NextStaysOnThisSite(t *testing.T) {
	r := newExternalLoginRig(t)
	r.member(aliceUpstream, 0)
	r.waitAvailable(true)
	for next, want := range map[string]string{
		"/logs?q=a%3Bb": "/logs?q=a%3Bb", "": "", "//evil.example.net": "", "https://evil.example.net/x": "", "/\\evil.example.net": "",
		"/\t/evil.example.net": "", "logs": "", "javascript:alert(1)": "",
	} {
		if l := r.newBrowser().signIn(aliceUpstream, next); l.Get("ok") != "1" || l.Get("next") != want {
			t.Errorf("next = %q：%v，want %q", next, l.Values, want)
		}
	}
}

// 预先批准的人几个浏览器一起第一次登录：都登得上，只建一个账号、名单上的等级；名单只用掉一次，批准也只记一次
func TestExternalLogin_ConcurrentFirstSignIn(t *testing.T) {
	r := newExternalLoginRig(t)
	r.preapprove(aliceUpstream.Email, 2)
	r.waitAvailable(true)
	const browsers = 6
	callbacks, bs := make([]string, browsers), make([]*browser, browsers)
	for i := range browsers {
		bs[i] = r.newBrowser()
		callbacks[i] = bs[i].callbackAs(bs[i].begin("/"), aliceUpstream)
	}
	results := make([]landing, browsers)
	var wg sync.WaitGroup
	for i := range browsers {
		wg.Go(func() { results[i] = bs[i].finish(callbacks[i]) })
	}
	wg.Wait()
	for i, l := range results {
		if l.Get("ok") != "1" {
			t.Errorf("第 %d 个没登录上：%v", i, l.Values)
		}
	}
	if people := r.people(); len(people) != 1 || people[0].Role != 2 {
		t.Errorf("建出了 %d 个账号 %+v", len(people), people)
	}
	if admissions := r.admissions(); len(admissions.Preapproved)+len(admissions.Waiting) != 0 {
		t.Errorf("名单用过就去掉，也没有人在等：%+v", admissions)
	}
	if n := r.auditCount(database.AuditActionApprove, browsers+1); n != 1 {
		t.Errorf("按名单放行记了 %d 次", n)
	}
}

// 以前经同一个签发方登录建的账号：还是那个账号，等级、用户名都在；上游名换成配置里的。
// 账号密码登录进不去它；同邮箱的本地账号与它不相干
func TestExternalLogin_ExistingAccountsAndOtherKinds(t *testing.T) {
	r := newExternalLoginRig(t)
	ctx := context.Background()
	old := &database.SocialUser{Username: "bob", Status: 1, Upstream: "127.0.0.1", SocialProfile: database.SocialProfile{DisplayName: "Bob"}}
	if err := r.db.SocialAccount.CreateWithIdentity(ctx, old, &database.SocialIdentity{Issuer: r.up.URL, Subject: bobUpstream.Key}); err != nil {
		t.Fatal(err)
	}
	if err := r.db.User.ChangeRole(ctx, old.ID, 2); err != nil {
		t.Fatal(err)
	}
	local := &database.User{Username: "alice", Email: aliceUpstream.Email, Role: 3, Status: 1}
	if err := r.db.LocalAccount.Create(ctx, local); err != nil {
		t.Fatal(err)
	}
	r.member(aliceUpstream, 0)
	r.waitAvailable(true)

	if _, me := r.me(r.newBrowser().signIn(bobUpstream, "")); me.User.ID != old.ID || me.Level != 2 || me.User.Username != "bob" || me.User.Name != "Bob (google)" {
		t.Errorf("以前的账号 %+v", me.User)
	}
	if _, me := r.me(r.newBrowser().signIn(aliceUpstream, "")); me.User.ID == local.ID || me.Level != 0 {
		t.Errorf("同邮箱的本地管理员不该被认成同一个人：%+v", me.User)
	}
	for _, name := range []string{"bob", "Bob (google)", ""} {
		if code := r.send(http.MethodPost, "/api/v2/user/login", "", fmt.Sprintf(`{"username":%q,"password":"any-placeholder"}`, name), nil); code == http.StatusOK {
			t.Errorf("用账号密码登进了第三方账号 %q", name)
		}
	}
}

// 管理员对第三方账号：改等级、停用、删除都行，审计写得清是谁；删掉之后同一个人再来是一次新的申请
func TestExternalLogin_AdminManagesSocialAccounts(t *testing.T) {
	r := newExternalLoginRig(t)
	r.waitAvailable(true)
	r.member(bobUpstream, 3)
	r.member(aliceUpstream, 0)
	access, _ := r.me(r.newBrowser().signIn(bobUpstream, ""))
	aliceAccess, alice := r.me(r.newBrowser().signIn(aliceUpstream, ""))
	seen := len(r.audits(2))
	post := func(path, body string) {
		t.Helper()
		if code := r.send(http.MethodPost, path, access, body, nil); code != http.StatusOK {
			t.Fatalf("%s：%d", path, code)
		}
	}
	level := func() int {
		var body struct{ Data struct{ Level int } }
		r.getJSON("/api/v2/auth/me", aliceAccess, &body)
		return body.Data.Level
	}

	post("/api/v2/user/update-role", fmt.Sprintf(`{"userId":%d,"role":2}`, alice.User.ID))
	if level() != 2 {
		t.Errorf("改等级后是 %d 级", level())
	}
	post("/api/v2/user/update-status", fmt.Sprintf(`{"userId":%d,"status":0}`, alice.User.ID))
	if level() != 0 {
		t.Error("停用后已登录的下一次请求就该失效")
	}
	post("/api/v2/user/delete", fmt.Sprintf(`{"userId":%d}`, alice.User.ID))
	if l := r.newBrowser().signIn(aliceUpstream, ""); l.Get("error") != "applied" || l.refresh != "" {
		t.Errorf("删掉之后再来 %v", l.Values)
	}
	if waiting := r.admissions().Waiting; len(waiting) != 1 || waiting[0].ID == alice.User.ID {
		t.Errorf("删掉之后再来是一次新的申请：%+v", waiting)
	}
	managed := 0
	for _, entry := range r.audits(seen + 4) {
		if !strings.HasPrefix(entry.Path, "/api/v2/user/") {
			continue
		}
		managed++
		if entry.Username != "Bob (google)" || entry.Target == nil || entry.Target.Name != "Alice (google)" {
			t.Errorf("审计 %s：谁 %q、对象 %+v", entry.Path, entry.Username, entry.Target)
		}
	}
	if managed != 3 {
		t.Errorf("审计里有 %d 次管理操作，want 3", managed)
	}
}

// 上游连不上：主控照常起来、健康检查照过；按钮说暂时不能用，点了也说得清；恢复之后自己变回来
func TestExternalLogin_UpstreamDown(t *testing.T) {
	var up atomic.Bool
	var issuer *httptest.Server
	issuer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"issuer":%[1]q,"authorization_endpoint":"%[1]s/authorize","token_endpoint":"%[1]s/token","jwks_uri":"%[1]s/jwks","id_token_signing_alg_values_supported":["RS256"]}`, issuer.URL)
	}))
	defer issuer.Close()
	r := newExternalLoginRig(t, func(c *config.AppConfig) { c.OIDC.Issuer = issuer.URL })
	r.waitAvailable(false)
	if code := r.getJSON("/health", "", nil); code != http.StatusOK {
		t.Errorf("健康检查 %d", code)
	}
	if resp, to := r.newBrowser().get(r.base + "/api/v2/auth/federation/google/start?next=%2Fslo"); resp.StatusCode != http.StatusFound || to.Path != "/auth/callback" || to.EscapedFragment() != "error=unavailable&next=%2Fslo" {
		t.Errorf("上游连不上时点按钮：%d %v", resp.StatusCode, to)
	}
	up.Store(true)
	r.waitAvailable(true)
}

// 走完成功与失败的往返之后，日志、审计、链路里都搜不到授权码、state、密钥、刷新令牌、邮箱；对照的那几样一定搜得到
func TestExternalLogin_NothingSecretIsRecorded(t *testing.T) {
	exported, local := loggertest.CaptureExport(t)
	spans := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	r := newExternalLoginRig(t)
	r.waitAvailable(true)
	r.member(aliceUpstream, 0)
	secrets := map[string]string{"客户端密钥": r.up.ClientSecret, "cookie 密钥": externalCookieSecret, "邮箱": aliceUpstream.Email, "上游给的编号": aliceUpstream.Key}
	b := r.newBrowser()
	callback := b.callbackAs(b.begin("/"), aliceUpstream)
	parsed, _ := url.Parse(callback)
	secrets["授权码"], secrets["state"] = parsed.Query().Get("code"), parsed.Query().Get("state")
	secrets["刷新令牌"] = b.finish(callback).refresh
	if l := b.finish(callback); l.Get("error") != "state" {
		t.Fatalf("%v", l.Values)
	}
	badState := b.begin("/").Query().Get("state")
	secrets["另一个 state"] = badState
	b.finish(r.base + "/api/v2/auth/federation/google/callback?code=never-issued-code&state=" + url.QueryEscape(badState))
	secrets["换不到的授权码"] = "never-issued-code"

	recorded := map[string]string{"本机日志": local.String(), "导出的日志": fmt.Sprintf("%+v", exported.Records())}
	var audit, trace strings.Builder
	for _, entry := range r.audits(3) {
		fmt.Fprintf(&audit, "%+v\n", *entry)
	}
	for _, span := range spans.Ended() {
		fmt.Fprintf(&trace, "%s %v %v %v\n", span.Name(), span.Attributes(), span.Events(), span.Status())
	}
	recorded["审计"], recorded["链路"] = audit.String(), trace.String()
	for where, marker := range map[string]string{"本机日志": "外部登录成功", "导出的日志": "外部登录成功", "审计": "/api/v2/auth/federation/google/callback", "链路": "/api/v2/auth/federation/{provider}/callback"} {
		if !strings.Contains(recorded[where], marker) {
			t.Errorf("%s里连一定该有的 %q 都没有，这次搜索不算数：%.300s", where, marker, recorded[where])
		}
	}
	for what, secret := range secrets {
		if secret == "" {
			t.Fatalf("没拿到%s", what)
		}
		for where, text := range recorded {
			if strings.Contains(text, secret) || strings.Contains(text, url.QueryEscape(secret)) {
				t.Errorf("%s里有%s", where, what)
			}
		}
	}
}
