package atlhyper_master_v2

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/conformance"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"AtlHyper/atlhyper_master_v2/auth/programaccess"
	"AtlHyper/atlhyper_master_v2/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/atlhyper_master_v2/gateway/handler/admin"
	"AtlHyper/atlhyper_master_v2/model"
)

const programHost = "client.example.test"

// 完整走一遍，程序是官方开发包的客户端：没带令牌 → 发现文件 → 授权 → 登录（账号密码、外部账号各一遍）→ 允许 → 换令牌 → 调工具 →
// 令牌过期自己续 → 本人断开 → 再调被拒
func TestPrograms_RoundTrip(t *testing.T) {
	r := newProgramRig(t)
	alice, _ := r.local("alice")
	alice.access = "" // 还没登录
	dana := conformance.TestUser{Key: "dana", Email: "dana@example.test", Name: "Dana"}
	r.waitAvailable(true)
	for _, c := range []struct {
		name, who string
		signIn    func(page string) *webTab // 从允许页去登录，回到允许页
	}{
		{"账号密码", "alice", func(string) *webTab { alice.login("alice", alicePassword).want("登录", 200, ""); return alice }},
		{"外部账号", "Dana (google)", func(page string) *webTab { return r.socialSignIn(dana, page) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			var tab *webTab
			var asked *account.ConnectPrompt
			session, wire, err := programaccesstest.ConnectExpiring(t, r.endpoint(), programaccesstest.Web, func(authorizeURL string) string {
				request := r.open(authorizeURL)
				r.tab().post("/api/v2/auth/connect/request", account.ConnectRequest{Request: request}).want("没登录", 401, "login_required")
				tab = c.signIn("/connect?request=" + request)
				asked = tab.ask(request).Prompt
				var decided stepAnswer
				tab.press("allow", asked).want("允许", 200, "").into(&decided)
				return decided.Data.RedirectURL
			})
			if err != nil {
				t.Fatalf("%v；走过 %v", err, wire.Visited())
			}
			// 开发包换令牌时先试一次别的认证方式；拿到的令牌一到手就过期，所以会连着续
			visited := slices.Compact(slices.DeleteFunc(wire.Visited(), func(v string) bool { return v == "POST /oauth/token 401" }))
			for i, step := range []string{"POST /mcp 401", "GET /.well-known/oauth-protected-resource/mcp 200", "GET /.well-known/oauth-authorization-server 200", "POST /oauth/token 200", "POST /mcp 200"} {
				if i >= len(visited) || visited[i] != step {
					t.Fatalf("第 %d 步应为 %s：%v", i+1, step, visited)
				}
			}
			if asked.Program != (account.ProgramView{ID: programaccesstest.Web.ID, Host: programHost, ClaimedName: "Example Assistant"}) ||
				asked.Account.Name != c.who || asked.ReturnsTo != "assistant.example.test" || asked.ReturnsToThisComputer {
				t.Errorf("允许页：%+v", asked)
			}
			con := &connection{r, session, wire}
			first := wire.AccessToken()
			result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_clusters"})
			if err != nil || result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "shop-cluster") {
				t.Fatalf("调工具：%+v %v", result, err)
			}
			if wire.AccessToken() == first {
				t.Error("令牌过期了，开发包没有续")
			}
			con.wantAlive("续来的那一张")

			view := tab.programs()
			if !view.Enabled || view.Endpoint != r.endpoint() || len(view.Programs) != 1 || view.Programs[0].Host != programHost || view.Programs[0].LastUsedAt == nil || view.Programs[0].ConnectedAt.IsZero() {
				t.Fatalf("已连接的程序：%+v", view)
			}
			tab.post("/api/v2/auth/account/programs/disconnect", account.DisconnectRequest{ProgramID: view.Programs[0].ID}).want("断开", 200, "")
			con.wantCut("本人断开之后", programaccesstest.Web)
			if left := tab.programs().Programs; len(left) != 0 {
				t.Errorf("断开之后还列着：%+v", left)
			}
		})
	}
	want := []string{"Dana (google)→" + programHost + " 成了", "alice→" + programHost + " 成了"}
	for _, action := range []string{"allow", "disconnect"} {
		if got := r.audited(action, 2); !slices.Equal(got, want) {
			t.Errorf("审计 %s：%q，应为 %q", action, got, want)
		}
	}
}

// 第一次问，之后网页版的不再问；送回本机的程序证明不了自己是谁，每次都问，页面要多提醒一句
func TestPrograms_AskedOnceExceptOnThisComputer(t *testing.T) {
	r := newProgramRig(t)
	alice, _ := r.local("alice")
	count := func(p programaccesstest.Program) (asked int) {
		for range 2 {
			_, _, err := programaccesstest.Connect(t, r.endpoint(), p, func(u string) string {
				step := alice.ask(r.open(u))
				if step.Prompt == nil {
					return step.RedirectURL
				}
				asked++
				if step.Prompt.ReturnsToThisComputer != (p == programaccesstest.Desktop) {
					t.Errorf("%s：%+v", p.ID, step.Prompt)
				}
				if p == programaccesstest.Desktop && step.Prompt.ReturnsTo != "localhost:53682" {
					t.Errorf("送去 %s", step.Prompt.ReturnsTo)
				}
				var decided stepAnswer
				alice.press("allow", step.Prompt).want("允许", 200, "").into(&decided)
				return decided.Data.RedirectURL
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		return asked
	}
	if n := count(programaccesstest.Web); n != 1 {
		t.Errorf("网页版的问了 %d 次", n)
	}
	if n := count(programaccesstest.Desktop); n != 2 {
		t.Errorf("本机的问了 %d 次", n)
	}
	if list := alice.programs().Programs; len(list) != 2 {
		t.Errorf("同一个程序连几次合成一项：%+v", list)
	}
}

// 点拒绝：程序得到 access_denied，什么都没留下
func TestPrograms_Deny(t *testing.T) {
	r := newProgramRig(t)
	alice, _ := r.local("alice")
	_, _, err := programaccesstest.Connect(t, r.endpoint(), programaccesstest.Web, func(u string) string {
		var decided stepAnswer
		alice.press("deny", alice.ask(r.open(u)).Prompt).want("拒绝", 200, "").into(&decided)
		return decided.Data.RedirectURL
	})
	if err == nil || !strings.Contains(err.Error(), "access_denied") {
		t.Errorf("程序应当知道被拒绝了：%v", err)
	}
	if list := alice.programs().Programs; len(list) != 0 {
		t.Errorf("%+v", list)
	}
	if got := r.audited("deny", 1); !slices.Equal(got, []string{"alice→" + programHost + " 成了"}) {
		t.Errorf("审计：%q", got)
	}
}

// 该断开的地方都断开，别人的不受影响：本人改密码、凭设定码设密码、按「怀疑被盗」重置、停用、删除；「忘了密码」发码不断
func TestPrograms_CutWhenTheyShouldBe(t *testing.T) {
	yes, no := true, false
	r := newProgramRig(t)
	other, _ := r.local("carol")
	others := r.connect(other, programaccesstest.Web)
	code := func(id int64, revokeNow *bool) *admin.SetupCodeView {
		var got issued
		r.ops.post("/api/v2/user/setup-code", admin.SetupCodeRequest{UserID: id, RevokeNow: revokeNow}).want("发码", 200, "").into(&got)
		if got.Data.ProgramsKept {
			t.Error("说没断干净")
		}
		return &got.Data
	}
	status := func(id int64, to int) {
		r.ops.post("/api/v2/user/update-status", map[string]any{"userId": id, "status": to}).want("启停", 200, "")
	}
	var forgot *admin.SetupCodeView
	for i, c := range []struct {
		name string
		do   func(tab *webTab, id int64)
	}{
		{"改密码", func(tab *webTab, _ int64) {
			var set account.PasswordSetResponse
			tab.post("/api/v2/auth/account/password", account.ChangePasswordRequest{CurrentPassword: alicePassword, NewPassword: "a brand new password"}).want("改密码", 200, "").into(&set)
			if set.ProgramsKept {
				t.Error("说没断干净")
			}
		}},
		{"凭设定码设密码", func(_ *webTab, id int64) {
			r.tab().setPassword(forgot, "a brand new password").want("设密码", 200, "")
		}},
		{"怀疑被盗", func(_ *webTab, id int64) { code(id, &yes) }},
		{"删除", func(_ *webTab, id int64) {
			r.ops.post("/api/v2/user/delete", admin.UserIDRequest{UserID: id}).want("删除", 200, "")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tab, id := r.local("user-" + string(rune('a'+i)))
			web, desktop := r.connect(tab, programaccesstest.Web), r.connect(tab, programaccesstest.Desktop)
			forgot = code(id, &no)
			web.wantAlive("「忘了密码」只发了码")
			c.do(tab, id)
			web.wantCut(c.name, programaccesstest.Web)
			desktop.wantCut(c.name, programaccesstest.Desktop)
			others.wantAlive("别人" + c.name)
		})
	}
	for name, account := range map[string]func() (*webTab, int64){
		"本地账号": func() (*webTab, int64) { return r.local("dave") },
		"外部账号": func() (*webTab, int64) {
			return r.social(conformance.TestUser{Key: "erin", Email: "erin@example.test", Name: "Erin"})
		},
	} {
		t.Run("停用"+name, func(t *testing.T) {
			tab, id := account()
			con := r.connect(tab, programaccesstest.Web)
			status(id, 0)
			con.wantCut("停用之后", programaccesstest.Web)
			status(id, 1)
			con.wantCut("重新启用之后", programaccesstest.Web)
			others.wantAlive("别人停用" + name)
			r.ops.post("/api/v2/user/delete", admin.UserIDRequest{UserID: id}).want("删除"+name, 200, "")
		})
	}
	// 删了的人在库里一行都不留
	var rows int
	if err := r.db.Conn.QueryRow(`SELECT (SELECT COUNT(*) FROM idp_mcp_refresh_tokens WHERE user_id NOT IN (SELECT CAST(id AS TEXT) FROM users)) + (SELECT COUNT(*) FROM idp_mcp_consents WHERE user_id NOT IN (SELECT CAST(id AS TEXT) FROM users))`).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("删了的人还留着 %d 行 %v", rows, err)
	}
}

// 看得到多少由他当时的等级定：降级之后，同一张令牌下一次就只看得到少的那些；允许页上说的也跟着变
func TestPrograms_FollowTheCurrentLevel(t *testing.T) {
	r := newProgramRig(t)
	alice, id := r.local("alice")
	con := r.connect(alice, programaccesstest.Web)
	at1 := con.tools()
	level := func(to int) {
		r.ops.post("/api/v2/user/update-role", map[string]any{"userId": id, "role": to}).want("改等级", 200, "")
	}
	see := func() (kinds []model.MCPDataKind) {
		_, _, err := programaccesstest.Connect(t, r.endpoint(), programaccesstest.Desktop, func(u string) string {
			kinds = alice.ask(r.open(u)).Prompt.CanSee
			return ""
		})
		if err == nil {
			t.Error("没点允许就连上了")
		}
		return kinds
	}
	see1 := see()
	level(0)
	at0, see0 := con.tools(), see()
	if len(at0) >= len(at1) || !slices.Contains(at1, "query_logs") || slices.Contains(at0, "query_logs") || !slices.Contains(at0, "get_cluster_overview") {
		t.Errorf("降级前 %v\n降级后 %v", at1, at0)
	}
	if !slices.Contains(see1, model.MCPSeesLogs) || slices.Contains(see0, model.MCPSeesLogs) || !slices.Contains(see0, model.MCPSeesIncidents) {
		t.Errorf("允许页：1 级 %v，0 级 %v", see1, see0)
	}
}

// 允许凭证只给这个人、这一次用
func TestPrograms_TicketsAreOnePersonsOnly(t *testing.T) {
	r := newProgramRig(t)
	alice, _ := r.local("alice")
	mallory, malloryID := r.local("mallory")
	tried := false
	_, _, err := programaccesstest.Connect(t, r.endpoint(), programaccesstest.Web, func(u string) string {
		if tried { // 没连上时开发包会再来一次
			return ""
		}
		tried = true
		request := r.open(u)
		prompt := alice.ask(request).Prompt
		mallory.press("allow", prompt).want("页面上写的是别人", 409, "connect_account_changed")
		mallory.post("/api/v2/auth/connect/allow", account.ConnectDecision{Ticket: prompt.Ticket, AccountID: malloryID}).want("拿别人的凭证来交", 410, "connect_expired")
		r.tab().press("allow", prompt).want("没登录", 401, "login_required")
		alice.post("/api/v2/auth/connect/allow", account.ConnectDecision{Ticket: prompt.Ticket + "x", AccountID: prompt.Account.ID}).want("改过的凭证", 410, "connect_expired")
		return ""
	})
	if err == nil {
		t.Error("不该连上")
	}
	alice.post("/api/v2/auth/connect/request", account.ConnectRequest{Request: "never-issued"}).want("不是这里发的", 410, "connect_expired")
	for name, tab := range map[string]*webTab{"alice": alice, "mallory": mallory} {
		if list := tab.programs().Programs; len(list) != 0 {
			t.Errorf("%s 名下有 %+v", name, list)
		}
	}
	if got := r.audited("allow", 4); !slices.Equal(got, []string{"alice→ 没成 connect_expired", "mallory→ 没成 connect_account_changed", "mallory→ 没成 connect_expired", "→ 没成 Unauthorized"}) {
		t.Errorf("审计：%q", got)
	}
}

// 不信任的程序、读不到说明文件的：到允许页上说明，⛔ 不送回它给的地址
func TestPrograms_UntrustedAndUnreachable(t *testing.T) {
	r := newProgramRig(t)
	authorize := func(client, redirect string) *url.URL {
		q := url.Values{"response_type": {"code"}, "client_id": {client}, "redirect_uri": {redirect}, "resource": {r.endpoint()}, "scope": {"read"}, "state": {"s"},
			"code_challenge": {strings.Repeat("a", 43)}, "code_challenge_method": {"S256"}}
		resp, to := r.newBrowser().get(r.base + "/oauth/authorize?" + q.Encode())
		if to == nil {
			t.Fatalf("%s：%d", client, resp.StatusCode)
		}
		return to
	}
	for name, c := range map[string]struct{ client, redirect, want string }{
		"不在信任的名单里": {"https://evil.example.test/oauth/web", "https://evil.example.test/callback", "/connect?failed=invalid_request"},
		"没登记的回调地址": {programaccesstest.Web.ID, "https://evil.example.test/callback", "/connect?failed=invalid_request"},
		"读不到说明文件":  {programaccesstest.TrustedPrefix + "missing", "https://client.example.test/callback", "/connect?failed=program_unavailable"},
	} {
		if to := authorize(c.client, c.redirect); to.RequestURI() != c.want || to.Host != strings.TrimPrefix(r.base, "http://") {
			t.Errorf("%s：送去了 %s，应为 %s", name, to, c.want)
		}
	}
	if to := authorize(programaccesstest.Web.ID, programaccesstest.Web.Callback); to.Path != "/connect" || to.Query().Get("request") == "" {
		t.Errorf("对照：%s", to)
	}
}

// 没打开 MCP 入口：程序来问得到 404 与一句话；「已连接的程序」照样打得开，说没打开
func TestPrograms_Off(t *testing.T) {
	r := newLocalRig(t)
	ops := r.tab()
	ops.login("ops", opsPassword).want("登录", 200, "")
	if view := ops.programs(); view.Enabled || view.Endpoint != "" || len(view.Programs) != 0 {
		t.Errorf("%+v", view)
	}
	if status, challenge := r.callMCP("x"); status != http.StatusNotFound || challenge != "" {
		t.Errorf("MCP 地址：%d %q", status, challenge)
	}
	ops.post("/api/v2/auth/connect/request", account.ConnectRequest{Request: "x"}).want("允许页", 404, "not_found")
	var set account.PasswordSetResponse
	ops.post("/api/v2/auth/account/password", account.ChangePasswordRequest{CurrentPassword: opsPassword, NewPassword: "a brand new password"}).want("改密码照常", 200, "").into(&set)
	if set.ProgramsKept {
		t.Error("说没断干净")
	}
}

// 内核的表结构版本不够（升了内核而没加迁移）就不启动，不等到有程序来连接才报错；对照：版本够时同一套参数装得起来
func TestPrograms_OldKernelSchemaStopsStartup(t *testing.T) {
	r := newLocalRig(t)
	start := func() error {
		_, err := newProgramAccess(t.Context(), r.config, r.db, programaccess.DocumentTransport{})
		return err
	}
	if err := start(); err != nil {
		t.Fatalf("版本够：%v", err)
	}
	if _, err := r.db.Conn.Exec(`DELETE FROM idp_schema_versions WHERE component = 'mcpaccess'`); err != nil {
		t.Fatal(err)
	}
	if err := start(); err == nil {
		t.Error("版本不够应当起不来")
	}
}
