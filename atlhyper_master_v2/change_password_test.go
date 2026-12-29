package atlhyper_master_v2

import (
	"net/http"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
)

// 本人改密码：他的每一条登录都作废，改的这台也是，连着的外部程序断开；之后只有新密码进得来。
// 「登录过的设备」的凭据不是登录：留着、换成新密码之后的那一份，别人把账号锁住时这个浏览器照样进得来
func TestChangePassword_SignsOutEverywhere(t *testing.T) {
	r := newProgramRig(t)
	here, _ := r.local("alice")
	there := r.tab()
	there.login("alice", alicePassword).want("另一个浏览器", 200, "")
	program := r.connect(there, programaccesstest.Web)
	copied := *here // 改之前这台手里的令牌与 Cookie

	const next = "a brand new password"
	changed := here.post("/api/v2/auth/account/password", account.ChangePasswordRequest{CurrentPassword: alicePassword, NewPassword: next}).want("改密码", 200, "")
	if strings.Contains(changed.raw, "accessToken") || !strings.Contains(changed.raw, `"sessionsKept":false`) || !strings.Contains(changed.raw, `"programsKept":false`) {
		t.Errorf("不给新的登录，写明都退干净了：%s", changed.raw)
	}
	if set := changed.header.Values("Set-Cookie"); here.refresh != "" || !strings.Contains(strings.Join(set, "\n"), handler.SessionCookieName+"=; Path="+handler.SessionCookiePath+"; Max-Age=0") {
		t.Errorf("这个浏览器的登录 Cookie 要清掉：%v", set)
	}
	for name, tab := range map[string]*webTab{"改的这台": &copied, "另一个浏览器": there} {
		tab.send(http.MethodGet, "/api/v2/auth/account/programs", "").want(name+"的访问令牌", 401, "session_expired")
		tab.post("/api/v2/auth/session/refresh", nil).want(name+"的刷新 Cookie", 401, "session_expired")
	}
	program.wantCut("改完密码", programaccesstest.Web)

	r.tab().login("alice", alicePassword).want("旧密码", 401, "bad_credentials")
	r.tab().login("alice", next).want("新密码", 200, "")
	if here.device == "" || here.device == copied.device {
		t.Error("登录过的设备的凭据要留着、换成新的：旧密码时签的不再认")
	}
	stranger := r.tab()
	for range 10 {
		stranger.login("alice", "guess")
	}
	r.tab().login("alice", next).want("被别人锁住了", 429, "account_locked")
	here.access = ""
	here.login("alice", next).want("改密码的这台照样进得来", 200, "")
	if here.me() != "alice" {
		t.Errorf("登录之后是 %q", here.me())
	}
}
