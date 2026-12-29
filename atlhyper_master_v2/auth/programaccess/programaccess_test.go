package programaccess

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/clientmeta/clientmetatest"
	"github.com/bukahou/akasha/pkg/idp/resource"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
	"AtlHyper/common/logger/loggertest"
)

const (
	siteURL  = "https://atlhyper.example.com"
	program  = "https://client.example.test/oauth/web"
	callback = "https://client.example.test/callback"
	verifier = "verifier-verifier-verifier-verifier-verifier-1"
	// challenge 上面那一个的 S256
	challenge = "EqEGs5pIMuljbpLTjRMiwvPGs2tOQNVxme9rjGjCFD0"
)

type rig struct {
	*ProgramAccess
	t     *testing.T
	db    *database.DB
	site  *clientmetatest.Server
	alice int64
	mux   *http.ServeMux
}

func newRig(t *testing.T, change ...func(*Config)) *rig {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	site := clientmetatest.NewServer(t)
	site.ServeJSON(`{"client_id":"`+program+`","client_name":"Example Assistant","redirect_uris":["`+callback+`"]}`, "")
	alice := &database.SocialUser{InternalID: "k-alice", Status: database.UserStatusActive, Upstream: "google", SocialProfile: database.SocialProfile{DisplayName: "Alice"}}
	if err := db.SocialAccount.CreateWithIdentity(context.Background(), alice, &database.SocialIdentity{Issuer: "https://id.example.com", Subject: "alice"}); err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, db: db, site: site, alice: alice.ID}
	r.ProgramAccess = r.assemble(scopes, change...)
	return r
}

// assemble 对着同一个库再装配一个（重启、换了配置之后的主控）
func (r *rig) assemble(offered []resource.Scope, change ...func(*Config)) *ProgramAccess {
	r.t.Helper()
	cfg := Config{DB: r.db.Conn, Users: r.db.User, RootKey: "program-access-test-root-key-placeholder", Enabled: true, PublicURL: siteURL,
		TrustedPrograms: []string{"https://client.example.test/oauth/"}, Transport: DocumentTransport{Dial: r.site.Dial, RootCAs: r.site.RootCAs()}}
	for _, c := range change {
		c(&cfg)
	}
	access, err := newProgramAccess(cfg, offered)
	if err != nil {
		r.t.Fatal(err)
	}
	r.mux = http.NewServeMux()
	access.Register(r.mux)
	return access
}

func (r *rig) serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req)
	return rec
}

// request 程序来连接：返回允许页地址里的句柄
func (r *rig) request() string {
	r.t.Helper()
	q := url.Values{"response_type": {"code"}, "client_id": {program}, "redirect_uri": {callback}, "resource": {siteURL + "/mcp"}, "state": {"s"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}}
	rec := r.serve(httptest.NewRequest(http.MethodGet, siteURL+"/oauth/authorize?"+q.Encode(), nil))
	to, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || to.Path != PagePath || to.Query().Get(RequestParam) == "" {
		r.t.Fatalf("授权端点：%d %s", rec.Code, rec.Header().Get("Location"))
	}
	return to.Query().Get(RequestParam)
}

// ticket 允许页问了：返回允许凭证
func (r *rig) ticket(access *ProgramAccess, handle string) string {
	r.t.Helper()
	step, err := access.Continue(context.Background(), handle, r.alice)
	if err != nil || step.Prompt == nil {
		r.t.Fatalf("应当要问：%+v %v", step, err)
	}
	return step.Prompt.Ticket
}

// connect 走完一遍，返回访问令牌
func (r *rig) connect(access *ProgramAccess) string {
	r.t.Helper()
	token, _ := r.connectBoth(access)
	return token
}

// connectBoth 同上，连同续期令牌
func (r *rig) connectBoth(access *ProgramAccess) (token, refresh string) {
	r.t.Helper()
	decision, err := access.Allow(context.Background(), r.ticket(access, r.request()), r.alice)
	if err != nil || decision.ProgramID != program {
		r.t.Fatalf("允许：%+v %v", decision, err)
	}
	back, _ := url.Parse(decision.RedirectURL)
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {program}, "code": {back.Query().Get("code")}, "code_verifier": {verifier}, "redirect_uri": {callback}, "resource": {siteURL + "/mcp"}}
	req := httptest.NewRequest(http.MethodPost, siteURL+"/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := r.serve(req)
	token, refresh = field(rec.Body.String(), "access_token"), field(rec.Body.String(), "refresh_token")
	if rec.Code != http.StatusOK || token == "" || refresh == "" {
		r.t.Fatalf("换令牌：%d %s", rec.Code, rec.Body)
	}
	return token, refresh
}

// field JSON 应答里的一个字符串，没有时为空
func field(body, name string) string {
	var all map[string]any
	_ = json.Unmarshal([]byte(body), &all)
	value, _ := all[name].(string)
	return value
}

// call 拿着令牌调一次，返回状态码；到了里面时核对认出来的是谁
func (r *rig) call(access *ProgramAccess, token string) int {
	r.t.Helper()
	h := access.Protect(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		if caller, err := access.CallerFrom(req.Context()); err != nil || caller.User.ID != r.alice || caller.ProgramID != program || req.Header.Get("Authorization") != "" {
			r.t.Errorf("认出来的是 %+v %v", caller, err)
		}
	}), 1<<10)
	req := httptest.NewRequest(http.MethodPost, siteURL+"/mcp", strings.NewReader("{}"))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req.WithContext(WithSource(req.Context(), "203.0.113.7")))
	return rec.Code
}

// 看过之后权限的登记变了（换了版本重启）：再点允许要重新看一遍，重新看过的点了就成。对照：没变的，重启之后照样点得成
func TestAllow_PermissionsChangedMeanwhile(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	if _, err := r.assemble(scopes).Allow(ctx, r.ticket(r.ProgramAccess, r.request()), r.alice); err != nil {
		t.Errorf("对照：%v", err)
	}
	if err := r.DisconnectAll(ctx, r.alice); err != nil {
		t.Fatal(err)
	}
	handle := r.request()
	seen := r.ticket(r.ProgramAccess, handle)
	next := r.assemble(append([]resource.Scope{{Name: "write"}}, scopes...))
	if _, err := next.Allow(ctx, seen, r.alice); !errors.Is(err, ErrPromptChanged) {
		t.Errorf("权限的登记变了：%v", err)
	}
	if list, err := next.Connections(ctx, r.alice); err != nil || len(list) != 0 {
		t.Errorf("什么都不该留下：%+v %v", list, err)
	}
	if _, err := next.Allow(ctx, r.ticket(next, handle), r.alice); err != nil {
		t.Errorf("重新看过再点：%v", err)
	}
}

// 在允许页上停太久：超过 5 分钟要重新看一遍，看过再点就成；从程序发起算起超过 10 分钟就过期了，要回到程序里重来
func TestAllow_LeftOpenTooLong(t *testing.T) {
	r := newRig(t)
	handle := r.request()
	real := time.Now()
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		time.Sleep(time.Until(real)) // 泡泡里的钟从 2000 年走起：先走到现在
		ticket := r.ticket(r.ProgramAccess, handle)
		time.Sleep(6 * time.Minute)
		if _, err := r.Allow(ctx, ticket, r.alice); !errors.Is(err, ErrPromptChanged) {
			t.Errorf("停了 6 分钟：%v", err)
		}
		again := r.ticket(r.ProgramAccess, handle)
		time.Sleep(3 * time.Minute)
		if _, err := r.Allow(ctx, again, r.alice); err != nil {
			t.Errorf("重新看过、3 分钟内点的：%v", err)
		}
		time.Sleep(3 * time.Minute)
		if _, err := r.Continue(ctx, handle, r.alice); !errors.Is(err, ErrRequestExpired) {
			t.Errorf("过了 10 分钟：%v", err)
		}
	})
}

// 关着的时候改了密码：以前开着时连上的，重新打开之后也不能再用。对照：没改过的照样能用
func TestDisconnectAll_WorksWhileSwitchedOff(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	token := r.connect(r.ProgramAccess)
	off := func(c *Config) { c.Enabled, c.PublicURL, c.TrustedPrograms = false, "", nil }
	switchedOff := r.assemble(scopes, off)
	if list, err := switchedOff.Connections(ctx, r.alice); err != nil || len(list) != 0 || switchedOff.Endpoint() != "" {
		t.Errorf("关着时不列：%+v %v", list, err)
	}
	if _, err := switchedOff.Continue(ctx, "x", r.alice); !errors.Is(err, ErrNotEnabled) {
		t.Errorf("关着时：%v", err)
	}
	if rec := r.serve(httptest.NewRequest(http.MethodGet, siteURL+"/.well-known/oauth-authorization-server", nil)); rec.Code != http.StatusNotFound {
		t.Errorf("关着时不挂端点：%d", rec.Code)
	}
	if got := r.call(r.assemble(scopes), token); got != http.StatusOK {
		t.Fatalf("对照：重新打开之后照样能用，得到 %d", got)
	}
	if err := r.assemble(scopes, off).DisconnectAll(ctx, r.alice); err != nil {
		t.Fatal(err)
	}
	if got := r.call(r.assemble(scopes), token); got != http.StatusUnauthorized {
		t.Errorf("关着时断开的，重新打开之后又能用了：%d", got)
	}
}

// 令牌被拒的原因写进日志（对方只知道无效），令牌本身不写；没带令牌是第一次来连接，不算被拒
func TestRefusedTokens_ReasonIsLogged(t *testing.T) {
	_, local := loggertest.CaptureExport(t)
	r, ctx := newRig(t), context.Background()
	refused := func(what, token, reason string) {
		t.Helper()
		before := local.String()
		if got := r.call(r.ProgramAccess, token); got != http.StatusUnauthorized {
			t.Errorf("%s：%d", what, got)
		}
		logged := strings.TrimPrefix(local.String(), before)
		if reason == "" && strings.Contains(logged, "被拒") {
			t.Errorf("%s不该记：%s", what, logged)
		}
		if reason != "" && (!strings.Contains(logged, "reason="+reason) || !strings.Contains(logged, "203.0.113.7")) {
			t.Errorf("%s应写 %s：%s", what, reason, logged)
		}
		if token != "" && strings.Contains(logged, token) {
			t.Errorf("%s：日志里有令牌", what)
		}
	}
	refused("没带", "", "")
	refused("样子不对", "not-one-of-ours", refusedMalformed)
	refused("服务账号的", "atlp_placeholder-unknown-not-real", refusedServiceToken)
	refused("没签过的", strings.Repeat("ab", 32), refusedUnknown)
	expired := r.connect(r.ProgramAccess)
	if _, err := r.db.Conn.Exec(`UPDATE idp_mcp_refresh_tokens SET access_expires_at = ?`, time.Now().Add(-time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	refused("到期的", expired, refusedExpired)
	if _, err := r.db.Conn.Exec(`UPDATE idp_mcp_refresh_tokens SET access_expires_at = ?`, time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	r.ProgramAccess = r.assemble(scopes, func(c *Config) { c.TrustedPrograms = nil })
	refused("程序不在信任的名单里了", expired, refusedNotTrusted)
	r.ProgramAccess = r.assemble(scopes)
	if got := r.call(r.ProgramAccess, expired); got != http.StatusOK {
		t.Fatalf("对照：%d", got)
	}
	if err := r.Disconnect(ctx, r.alice, program); err != nil {
		t.Fatal(err)
	}
	refused("断开了的", expired, refusedDisconnected)
	if strings.Contains(local.String(), expired) {
		t.Error("日志里有令牌")
	}
}

// 工具动手之前自己再查一次权限：令牌过得了外面那一道，没有「只读」这一种的仍不算
func TestCallerFrom_ChecksThePermissionItself(t *testing.T) {
	r := newRig(t)
	other := r.assemble([]resource.Scope{{Name: "something-else"}})
	token := r.connect(other)
	reached := false
	h := other.Protect(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		reached = true
		if caller, err := other.CallerFrom(req.Context()); !errors.Is(err, ErrNoCaller) {
			t.Errorf("%+v %v", caller, err)
		}
	}), 1<<10)
	req := httptest.NewRequest(http.MethodPost, siteURL+"/mcp", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+token)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !reached {
		t.Error("前提不成立：没过外面那一道")
	}
}

// 停用的人每次核对都被拒，⛔ 不说成令牌无效；库读不了时是「这会儿核对不了」，也不说成无效（程序会把好好的令牌扔掉）
func TestProtect_AccountAndDatabase(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	token := r.connect(r.ProgramAccess)
	if err := r.db.User.ChangeStatus(ctx, r.alice, database.UserStatusDisabled); err != nil {
		t.Fatal(err)
	}
	if got := r.call(r.ProgramAccess, token); got != http.StatusForbidden {
		t.Errorf("停用的：%d", got)
	}
	if err := r.db.User.ChangeStatus(ctx, r.alice, database.UserStatusActive); err != nil {
		t.Fatal(err)
	}
	broken := r.assemble(scopes, func(c *Config) { c.Users = brokenUsers{} })
	if got := r.call(broken, token); got != http.StatusServiceUnavailable {
		t.Errorf("读不了账号：%d", got)
	}
	if got := r.call(r.ProgramAccess, token); got != http.StatusOK {
		t.Errorf("对照：%d", got)
	}
}

type brokenUsers struct{}

func (brokenUsers) GetByID(context.Context, int64) (*database.User, error) {
	return nil, errors.New("disk I/O error")
}

// 服务账号不是人，不能授权程序；认不出的编号当没有这个人
func TestAccountUsable(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	bot := &database.User{Username: "ci-bot", Status: 1}
	if err := r.db.ServiceAccount.Create(ctx, bot); err != nil {
		t.Fatal(err)
	}
	m := usableMembers{users: r.db.User}
	for id, want := range map[string]bool{string(kernelID(r.alice)): true, string(kernelID(bot.ID)): false, "999": false, "": false, "x": false, "01": false, "+1": false} {
		if got, err := m.AccountUsable(ctx, account.UserID(id)); err != nil || got != want {
			t.Errorf("%q：%v %v，应为 %v", id, got, err, want)
		}
	}
}

// 默认信任 Claude 的；配置里的加在后面，写重了不算错，写坏了起不来并指出变量
func TestTrustedPrograms(t *testing.T) {
	r := newRig(t)
	if got := strings.Join(r.TrustedPrograms(), " "); got != DefaultTrustedPrograms+" https://client.example.test/oauth/" {
		t.Errorf("%s", got)
	}
	cfg := Config{DB: r.db.Conn, Users: r.db.User, RootKey: "program-access-test-root-key-placeholder", Enabled: true, PublicURL: siteURL + "/"}
	cfg.TrustedPrograms = []string{DefaultTrustedPrograms}
	access, err := NewProgramAccess(cfg)
	if err != nil || len(access.TrustedPrograms()) != 1 || access.Endpoint() != siteURL+"/mcp" {
		t.Errorf("%v %v", access, err)
	}
	cfg.TrustedPrograms = []string{"http://client.example.test/oauth/"}
	if _, err := NewProgramAccess(cfg); err == nil || !strings.Contains(err.Error(), "MASTER_MCP_TRUSTED_PROGRAMS") {
		t.Errorf("%v", err)
	}
}

// 内核的表结构版本不够就不启动
func TestCheckSchema(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	if err := r.CheckSchema(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.Conn.Exec(`DELETE FROM idp_schema_versions WHERE component = 'mcpaccess'`); err != nil {
		t.Fatal(err)
	}
	if err := r.CheckSchema(ctx); err == nil {
		t.Error("版本不够应当说出来")
	}
}
