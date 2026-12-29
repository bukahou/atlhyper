package atlhyper_master_v2

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"AtlHyper/atlhyper_master_v2/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/common/logger/loggertest"
)

// 允许、拒绝、断开只收 POST，别的网站（含同一个上级域名下的）发来的不算；没带内容的断开也不当成断开成功
func TestPrograms_OnlyOurOwnPagesCanPress(t *testing.T) {
	r := newProgramRig(t)
	alice, _ := r.local("alice")
	con := r.connect(alice, programaccesstest.Web)
	send := func(method, path, body string, headers map[string]string) int {
		req, _ := http.NewRequest(method, r.base+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+alice.access)
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	bodyOf := func(v any) string { raw, _ := json.Marshal(v); return string(raw) }
	disconnect := bodyOf(account.DisconnectRequest{ProgramID: programaccesstest.Web.ID})
	forged := []map[string]string{
		{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"},
		{"Origin": "https://evil.atlhyper.example.com", "Sec-Fetch-Site": "same-site"},
		{"Origin": "https://evil.example"}, // 不发 Sec-Fetch-Site 的旧浏览器
	}
	_, _, _ = programaccesstest.Connect(t, r.endpoint(), programaccesstest.Desktop, func(u string) string {
		prompt := alice.ask(r.open(u)).Prompt
		press := bodyOf(account.ConnectDecision{Ticket: prompt.Ticket, AccountID: prompt.Account.ID})
		for path, body := range map[string]string{"/api/v2/auth/connect/allow": press, "/api/v2/auth/connect/deny": press, "/api/v2/auth/account/programs/disconnect": disconnect, "/api/v2/auth/account/programs/disconnect-all": "{}"} {
			for _, headers := range forged {
				if got := send(http.MethodPost, path, body, headers); got != http.StatusForbidden {
					t.Errorf("%s %v：%d，应为 403", path, headers, got)
				}
			}
			if got := send(http.MethodGet, path, body, nil); got != http.StatusMethodNotAllowed {
				t.Errorf("GET %s：%d，应为 405", path, got)
			}
			if got := send(http.MethodPost, path, "", nil); got != http.StatusBadRequest {
				t.Errorf("%s 没有内容：%d，应为 400", path, got)
			}
		}
		return ""
	})
	con.wantAlive("上面那些都不该起作用")
	if list := alice.programs().Programs; len(list) != 1 {
		t.Errorf("%+v", list)
	}
	alice.post("/api/v2/auth/account/programs/disconnect", account.DisconnectRequest{}).want("没写断开哪一个", 400, "invalid_params")
	alice.post("/api/v2/auth/account/programs/disconnect", json.RawMessage(disconnect)).want("对照：本站页面发来的", 200, "")
	con.wantCut("本站页面发来的", programaccesstest.Web)
}

// 程序直接来调的几处不在给网页用的跨站防护里面：从别的网站来的也由它们自己回答，不会得到一个说不清原因的 403
func TestPrograms_TheirOwnDoorIsOutsideTheSiteGuard(t *testing.T) {
	r := newProgramRig(t)
	alice, _ := r.local("alice")
	con := r.connect(alice, programaccesstest.Web)
	send := func(path, contentType, body string, headers map[string]string) (*http.Response, string) {
		req, _ := http.NewRequest(http.MethodPost, r.base+path, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, string(raw)
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"x"}, "client_id": {programaccesstest.Web.ID}}.Encode()
	resp, body := send("/oauth/token", "application/x-www-form-urlencoded", form, map[string]string{"Origin": "https://inspector.example.test"})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, `"error"`) || resp.Header.Get("Access-Control-Allow-Origin") == "" {
		t.Errorf("令牌端点：%d %v %s", resp.StatusCode, resp.Header, body)
	}
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_clusters","arguments":{}}}`
	if resp, body := send("/mcp", "application/json", call, map[string]string{"Authorization": "Bearer " + con.wire.AccessToken()}); resp.StatusCode != http.StatusOK || resp.Header.Get("Mcp-Session-Id") != "" {
		t.Errorf("MCP 地址：%d %v %s", resp.StatusCode, resp.Header, body)
	}
	if resp, _ := send("/mcp", "application/json", call, map[string]string{"Authorization": "Bearer " + con.wire.AccessToken(), "Origin": "https://evil.example.test"}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("别的网站的网页拿着令牌来：%d，应由内核拒绝", resp.StatusCode)
	}
}

// 一次传得很慢的「允许」：人认过了、正文还没传完的时候，本人在别处改了密码。传完时那条登录已经不算数，不能让它点成
func TestPrograms_SlowAllowAfterThePasswordChanged(t *testing.T) {
	r := newProgramRig(t)
	alice, _ := r.local("alice") // 本人
	thief := r.tab()             // 拿着旧密码登录着的
	thief.login("alice", alicePassword).want("登录", 200, "")
	_, _, _ = programaccesstest.Connect(t, r.endpoint(), programaccesstest.Web, func(u string) string {
		prompt := thief.ask(r.open(u)).Prompt
		body, _ := json.Marshal(account.ConnectDecision{Ticket: prompt.Ticket, AccountID: prompt.Account.ID})
		conn, err := net.Dial("tcp", strings.TrimPrefix(r.base, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		fmt.Fprintf(conn, "POST /api/v2/auth/connect/allow HTTP/1.1\r\nHost: atlhyper\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", thief.access, len(body), body[:10])
		time.Sleep(200 * time.Millisecond) // 让它走到读正文那一步
		alice.post("/api/v2/auth/account/password", account.ChangePasswordRequest{CurrentPassword: alicePassword, NewPassword: "a brand new password"}).want("改密码", 200, "")
		_, _ = conn.Write(body[10:])
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("改完密码之后还是点成了：%d", resp.StatusCode)
		}
		return ""
	})
	alice.login("alice", "a brand new password").want("用新密码登录", 200, "")
	if list := alice.programs().Programs; len(list) != 0 {
		t.Errorf("留下了 %+v", list)
	}
}

// 点允许与改密码同时来，不管谁先谁后，做完之后拿着旧登录点的那一次都换不到能用的令牌
func TestPrograms_AllowRacingThePasswordChange(t *testing.T) {
	r := newProgramRig(t)
	alice, _ := r.local("alice")
	password := alicePassword
	verifier := strings.Repeat("v", 43)
	for round := range 25 {
		thief := r.tab()
		thief.login("alice", password).want("登录", 200, "")
		q := url.Values{"response_type": {"code"}, "client_id": {programaccesstest.Web.ID}, "redirect_uri": {programaccesstest.Web.Callback}, "resource": {r.endpoint()}, "scope": {"read"},
			"state": {"s"}, "code_challenge": {challengeOf(verifier)}, "code_challenge_method": {"S256"}}
		prompt := thief.ask(r.open(r.base + "/oauth/authorize?" + q.Encode())).Prompt
		next := fmt.Sprintf("a brand new password %d", round)
		var wg sync.WaitGroup
		var pressed answer
		wg.Go(func() {
			time.Sleep(time.Duration(round*2) * time.Millisecond) // 改密码要几十毫秒：把点允许挪到它中间的各处
			pressed = thief.press("allow", prompt)
		})
		alice.post("/api/v2/auth/account/password", account.ChangePasswordRequest{CurrentPassword: password, NewPassword: next}).want("改密码", 200, "")
		wg.Wait()
		password = next
		alice.login("alice", password).want("用新密码登录", 200, "")
		if pressed.status != http.StatusOK {
			continue
		}
		var step stepAnswer
		pressed.into(&step)
		back, _ := url.Parse(step.Data.RedirectURL)
		resp, err := http.PostForm(r.base+"/oauth/token", url.Values{"grant_type": {"authorization_code"}, "client_id": {programaccesstest.Web.ID}, "code": {back.Query().Get("code")},
			"code_verifier": {verifier}, "redirect_uri": {programaccesstest.Web.Callback}, "resource": {r.endpoint()}})
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Fatalf("第 %d 轮：改完密码之后，旧登录点的允许还换得到令牌", round)
		}
	}
	if list := alice.programs().Programs; len(list) != 0 {
		t.Errorf("留下了 %+v", list)
	}
}

// 走完往返之后，日志（本机的与导出的）、审计、链路里都搜不到令牌、授权码、允许凭证、句柄与 state；对照的那几样一定搜得到
func TestPrograms_NothingSecretIsRecorded(t *testing.T) {
	exported, local := loggertest.CaptureExport(t)
	spans := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	r := newProgramRig(t)
	alice, _ := r.local("alice")
	secrets := map[string]string{}
	session, wire, err := programaccesstest.ConnectExpiring(t, r.endpoint(), programaccesstest.Web, func(u string) string {
		authorize, _ := url.Parse(u)
		secrets["state"], secrets["code_challenge"] = authorize.Query().Get("state"), authorize.Query().Get("code_challenge")
		secrets["句柄"] = r.open(u)
		wrongMethod, _ := http.NewRequest(http.MethodPut, u, nil) // 出错的请求才写进 INFO 日志：看它写不写查询串
		if resp, err := http.DefaultClient.Do(wrongMethod); err != nil || resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%v %v", resp, err)
		}
		prompt := alice.ask(secrets["句柄"]).Prompt
		secrets["允许凭证"] = prompt.Ticket
		var decided stepAnswer
		alice.press("allow", prompt).want("允许", 200, "").into(&decided)
		return decided.Data.RedirectURL
	})
	if err != nil {
		t.Fatal(err)
	}
	con := &connection{r, session, wire}
	con.tools()
	con.wantAlive("调一次工具")
	alice.post("/api/v2/auth/account/programs/disconnect", account.DisconnectRequest{ProgramID: programaccesstest.Web.ID}).want("断开", 200, "")
	con.wantCut("断开之后", programaccesstest.Web)
	r.callMCP("atlp_placeholder-unknown-not-real")
	secrets["乱填的服务账号令牌"] = "atlp_placeholder-unknown-not-real"
	for name, value := range wire.Secrets() {
		secrets[name] = value
	}
	if len(secrets) < 10 {
		t.Fatalf("凭证没收齐：%d 个", len(secrets))
	}

	var audit, trace strings.Builder
	r.audited("disconnect", 1)
	for _, entry := range r.audits(1) {
		fmt.Fprintf(&audit, "%+v %+v\n", *entry, entry.Target)
	}
	for _, span := range spans.Ended() {
		fmt.Fprintf(&trace, "%s %v %v %v\n", span.Name(), span.Attributes(), span.Events(), span.Status())
	}
	recorded := map[string]string{"本机日志": local.String(), "导出的日志": fmt.Sprintf("%+v", exported.Records()), "审计": audit.String(), "链路": trace.String()}
	for where, markers := range map[string][]string{
		"本机日志":  {"consent.granted", "consent.revoked", "签发 token", "/oauth/authorize", "访问令牌被拒", "reason=disconnected", "reason=service_account_token", programaccesstest.Web.ID},
		"导出的日志": {"consent.granted", "访问令牌被拒"},
		"审计":    {"/api/v2/auth/connect/allow", programHost, "mcp_tool", "oauth:" + programaccesstest.Web.ID},
		"链路":    {"/api/v2/auth/connect/allow"},
	} {
		for _, marker := range markers {
			if !strings.Contains(recorded[where], marker) {
				t.Errorf("%s里连一定该有的 %q 都没有，这次搜索不算数", where, marker)
			}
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
