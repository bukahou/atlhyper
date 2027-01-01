package atlhyper_master

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/conformance"

	"AtlHyper/atlhyper_master/api/gateway/handler/account"
	"AtlHyper/atlhyper_master/api/gateway/handler/admin"
	"AtlHyper/atlhyper_master/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger/loggertest"
)

func (r *externalLoginRig) count(query string, args ...any) (n int) {
	r.t.Helper()
	if err := r.db.Conn.QueryRow(query, args...).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *externalLoginRig) exec(statement string, args ...any) {
	r.t.Helper()
	if _, err := r.db.Conn.Exec(statement, args...); err != nil {
		r.t.Fatalf("%s：%v", statement, err)
	}
}

// auditHas 审计里有没有这样一条（后台写，等一会儿）
func (r *externalLoginRig) auditHas(match func(*database.AuditLog) bool) bool {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if slices.ContainsFunc(r.audits(1), match) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// wantRefused 没让进来：原因对，没有登录、没有登录的 Cookie，next 还带着；more 是地址里另带的（成对的键与值）
func (r *externalLoginRig) wantRefused(what string, l landing, reason string, more ...string) {
	r.t.Helper()
	ok := l.Get("error") == reason && l.Get("ok") == "" && l.Get("next") == "/slo" && len(l.Values) == 2+len(more)/2 && l.refresh == ""
	for i := 0; i < len(more); i += 2 {
		ok = ok && l.Get(more[i]) == more[i+1]
	}
	if !ok {
		r.t.Errorf("%s：%v（%s = %q），want %s %v", what, l.Values, account.SessionCookieName, l.refresh, reason, more)
	}
}

// 从头走一遍：不在名单里的进不来，什么都没留下；管理员加进名单（大小写不论）之后再来就进来了，等级是名单上的，那一行成了注册过的；
// 注册过之后名单上只有这一行，大小写不同的同一个邮箱还是他
func TestMembers_ListedThenSignIn(t *testing.T) {
	r := newLocalRig(t)
	r.waitAvailable(true)
	ops := r.tab()
	ops.login("ops", opsPassword).want("登录", 200, "")
	r.wantRefused("不在名单里", r.newBrowser().signIn(aliceUpstream, "/slo"), "not_listed")
	if n := r.count(`SELECT (SELECT COUNT(*) FROM users) + (SELECT COUNT(*) FROM user_identities) + (SELECT COUNT(*) FROM auth_sessions WHERE upstream IS NOT NULL)`); n != 1 {
		t.Errorf("没让进来却留下了东西：除了 ops 还有 %d 样", n-1)
	}

	ops.post("/api/v2/user/add", admin.AddMembersRequest{Emails: []string{"ALICE@Example.com"}, Role: 2}).want("加进名单", 200, "")
	id := int64(r.count(`SELECT id FROM users WHERE email = 'alice@example.com' AND registered_at IS NULL`))
	access, me := r.me(r.newBrowser().signIn(aliceUpstream, "/slo"))
	if me.Level != 2 || me.User.ID != id || me.User.Name != "Alice (google)" || me.User.Email != "alice@example.com" {
		t.Errorf("加进名单之后 %+v %+v", me, me.User)
	}
	if code := r.getJSON("/api/v2/user/list", access, nil); code != http.StatusForbidden {
		t.Errorf("2 级不能管用户：%d", code)
	}
	row := ops.members()["Alice (google)"]
	if row.RegisteredAt == "" || row.AddedBy != "ops" || row.Upstream != "google" || len(ops.members()) != 2 {
		t.Errorf("成员页上的那一行 %+v", row)
	}
	shouting := aliceUpstream
	shouting.Email = "Alice@EXAMPLE.com"
	if _, again := r.me(r.newBrowser().signIn(shouting, "")); again.User.ID != id {
		t.Errorf("大小写不同的同一个邮箱：%+v", again.User)
	}

	var added, signedIn, refused int
	for _, entry := range r.audits(5) {
		switch {
		case entry.Action == "create" && entry.Resource == "user" && entry.Success && entry.Username == "ops" && entry.Target != nil && entry.Target.Name == "alice@example.com":
			added++
		case entry.Action == "login" && entry.Success && entry.UserID == id:
			signedIn++
		case entry.Action == "login" && !entry.Success && entry.ErrorMessage == "not_listed" && entry.UserID == 0:
			refused++
		}
	}
	if added != 1 || signedIn != 2 || refused != 1 {
		t.Errorf("审计：加了 %d、登录 %d、没让进 %d", added, signedIn, refused)
	}
}

// 上游没说邮箱验证过：在名单里也进不来，那一行还等着；说了之后就进来
func TestMembers_UnverifiedEmailDoesNotCount(t *testing.T) {
	r, upstream := newUnverifiedRig(t)
	r.waitAvailable(true)
	membershiptest.Listed(t, r.db, aliceUpstream.Email, 1)
	upstream.unverified.Store(true)
	r.wantRefused("没验证过", r.newBrowser().signIn(aliceUpstream, "/slo"), "not_admitted")
	if n := r.count(`SELECT COUNT(*) FROM users WHERE registered_at IS NOT NULL`); n != 0 {
		t.Error("名单里的那一行被占走了")
	}
	upstream.unverified.Store(false)
	if _, me := r.me(r.newBrowser().signIn(aliceUpstream, "/slo")); me.Level != 1 {
		t.Errorf("%+v", me)
	}
}

// 两个外部账号拿同一个邮箱同时来抢名单里的一行：只成一个，另一个说得出已经用外部账号注册过
func TestMembers_TwoAccountsForOneRow(t *testing.T) {
	r := newExternalLoginRig(t)
	membershiptest.Listed(t, r.db, aliceUpstream.Email, 1)
	r.waitAvailable(true)
	people := []conformance.TestUser{aliceUpstream, {Key: "sub-alice-2", Email: aliceUpstream.Email, Name: "Alice again"}}
	callbacks, bs, results := make([]string, 2), make([]*browser, 2), make([]landing, 2)
	for i, who := range people {
		bs[i] = r.newBrowser()
		callbacks[i] = bs[i].callbackAs(bs[i].begin("/slo"), who)
	}
	var wg sync.WaitGroup
	for i := range people {
		wg.Go(func() { results[i] = bs[i].finish(callbacks[i]) })
	}
	wg.Wait()
	loser := results[1]
	if results[0].Get("ok") != "1" {
		results[0], loser = results[1], results[0]
	}
	if results[0].Get("ok") != "1" {
		t.Fatalf("一个都没进来：%v", results)
	}
	r.wantRefused("没抢到的", loser, "registered_with_external", "registeredWith", "google")
	if n := r.count(`SELECT COUNT(*) FROM user_identities`); n != 1 {
		t.Errorf("绑了 %d 个外部身份", n)
	}
}

// 已经用密码注册过的邮箱来登 Google：进不来，说得出原来用的是密码；密码那边照常
func TestMembers_RegisteredWithPassword(t *testing.T) {
	r := newLocalRig(t)
	r.waitAvailable(true)
	ops := r.tab()
	ops.login("ops", opsPassword).want("登录", 200, "")
	id := membershiptest.Listed(t, r.db, aliceUpstream.Email, 1)
	var code issued
	ops.post("/api/v2/user/setup-code", admin.UserIDRequest{UserID: id}).want("给设定码", 200, "").into(&code)
	alice := r.tab()
	alice.setPassword(&code.Data, alicePassword).want("设密码", 200, "")
	r.wantRefused("用 Google 来", r.newBrowser().signIn(aliceUpstream, "/slo"), "registered_with_password")
	r.tab().login("Alice@example.com", alicePassword).want("密码照常", 200, "")
	if alice.me() == "" {
		t.Error("别人拿 Google 来试，不该动到他的登录")
	}
}

// changed 同一个人（编号不变），在上游把邮箱换成了 email
func changed(who conformance.TestUser, email string) conformance.TestUser {
	who.Email = email
	return who
}

// 登过之后在上游换了邮箱、新的不在名单里：没让进来，以前的登录、续期、连着的程序当场都不能用；换回原来的又进得来
func TestMembers_EmailChangedUpstream(t *testing.T) {
	r := newProgramRig(t)
	here, id := r.social(aliceUpstream)
	program := r.connect(here, programaccesstest.Web)
	bystander, _ := r.local("carol")
	moved := changed(aliceUpstream, "alice@elsewhere.example")
	r.wantRefused("换了邮箱", r.newBrowser().signIn(moved, "/slo"), "email_changed")
	if here.me() != "" {
		t.Error("以前的登录还能用")
	}
	here.post("/api/v2/auth/session/refresh", nil).want("续期", 401, "session_expired")
	program.wantCut("换了邮箱之后", programaccesstest.Web)
	if bystander.me() != "carol" {
		t.Error("别人的登录也断了")
	}
	if row := r.ops.members()["Alice (google)"]; row.Email != "alice@example.com" || row.RegisteredAt == "" || row.Role != 1 {
		t.Errorf("名单上的那一行不动：%+v", row)
	}
	if !r.auditHas(func(e *database.AuditLog) bool {
		return e.Action == "login" && !e.Success && e.ErrorMessage == "email_changed" && e.UserID == id
	}) {
		t.Error("审计里没有这一次")
	}
	if _, me := r.me(r.newBrowser().signIn(aliceUpstream, "")); me.User.ID != id {
		t.Errorf("换回来之后 %+v", me.User)
	}
}

// 该断的没断干净：不放他进来，也不说成已经退出（页面上是服务端出错，审计里写着是哪一样）；再来一次接着断
func TestMembers_EmailChangedButSomethingRemains(t *testing.T) {
	for what, c := range map[string]struct{ trigger, audited string }{
		"登录没退出成": {`CREATE TRIGGER stuck BEFORE UPDATE ON auth_sessions BEGIN SELECT RAISE(ABORT, 'stuck'); END`, "sessions_kept"},
		"程序没断干净": {`CREATE TRIGGER stuck BEFORE UPDATE ON idp_mcp_refresh_tokens BEGIN SELECT RAISE(ABORT, 'stuck'); END`, "programs_kept"},
	} {
		t.Run(what, func(t *testing.T) {
			r := newProgramRig(t)
			here, id := r.social(aliceUpstream)
			program := r.connect(here, programaccesstest.Web)
			moved := changed(aliceUpstream, "alice@elsewhere.example")
			r.exec(c.trigger)
			r.wantRefused("第一次", r.newBrowser().signIn(moved, "/slo"), "internal")
			if !r.auditHas(func(e *database.AuditLog) bool { return e.ErrorMessage == c.audited && !e.Success && e.UserID == id }) {
				t.Errorf("审计里没写是哪一样没断：%+v", r.audits(1))
			}
			if (here.me() == "") != (c.audited == "programs_kept") {
				t.Errorf("另一样照做：还登录着 = %q", here.me())
			}
			r.exec(`DROP TRIGGER stuck`)
			r.wantRefused("再来一次", r.newBrowser().signIn(moved, "/slo"), "email_changed")
			if here.me() != "" {
				t.Error("以前的登录还能用")
			}
			program.wantCut("再来一次之后", programaccesstest.Web)
		})
	}
}

// 把新邮箱加进名单：他回到原来的账号 —— 编号不变、连着的程序还在、等级按新的那一行，新的那一行没了；由系统记一条审计
func TestMembers_NewEmailListedBringsHimBack(t *testing.T) {
	r := newProgramRig(t)
	here, id := r.social(aliceUpstream)
	program := r.connect(here, programaccesstest.Web)
	moved := changed(aliceUpstream, "Alice@Elsewhere.example")
	r.ops.post("/api/v2/user/add", admin.AddMembersRequest{Emails: []string{"alice@elsewhere.example"}, Role: 2}).want("加进名单", 200, "")
	before := r.count(`SELECT COUNT(*) FROM users`)
	_, me := r.me(r.newBrowser().signIn(moved, "/slo"))
	if me.User.ID != id || me.Level != 2 || me.User.Email != "alice@elsewhere.example" {
		t.Errorf("%+v %+v", me, me.User)
	}
	program.wantAlive("在名单里的人换邮箱，没有理由断")
	if n := r.count(`SELECT COUNT(*) FROM users`); n != before-1 {
		t.Errorf("新的那一行还在：%d → %d", before, n)
	}
	if !r.auditHas(func(e *database.AuditLog) bool {
		return e.Action == "change_email" && e.Source == database.AuditSourceSystem && e.Success && e.Target.Name == "Alice (google)" && e.RequestBody == `{"from":"alice@example.com","to":"alice@elsewhere.example","role":2,"addedBy":"ops"}`
	}) {
		t.Error("系统做的这一件没有审计")
	}
	r.wantRefused("旧邮箱已经不在名单里", r.newBrowser().signIn(conformance.TestUser{Key: "sub-other", Email: aliceUpstream.Email, Name: "Other"}, "/slo"), "not_listed")
}

// 换成名单里别人的邮箱、换成没验证过的：都不算，照样断
func TestMembers_CannotMoveOntoSomebodyElse(t *testing.T) {
	r, upstream := newUnverifiedRig(t)
	r.waitAvailable(true)
	membershiptest.Listed(t, r.db, aliceUpstream.Email, 1)
	membershiptest.Listed(t, r.db, bobUpstream.Email, 3)
	_, alice := r.me(r.newBrowser().signIn(aliceUpstream, ""))
	upstream.unverified.Store(true)
	r.wantRefused("换成名单里别人的、没验证过", r.newBrowser().signIn(changed(aliceUpstream, bobUpstream.Email), "/slo"), "email_changed")
	upstream.unverified.Store(false)
	r.me(r.newBrowser().signIn(bobUpstream, ""))
	r.wantRefused("换成已经注册过的人的", r.newBrowser().signIn(changed(aliceUpstream, bobUpstream.Email), "/slo"), "email_changed")
	if u, _ := r.db.User.GetByID(t.Context(), alice.User.ID); u.Role != 1 || u.Email != aliceUpstream.Email {
		t.Errorf("%+v", u)
	}
}

// 管理员换掉一个人的邮箱：他原来的外部账号当场不算数，拿新邮箱来是原来的编号、等级；邮箱不变（让他重新注册）时原来的外部账号能再注册
func TestMembers_AdminChangesTheEmail(t *testing.T) {
	r := newProgramRig(t)
	here, id := r.social(aliceUpstream)
	change := func(email string) {
		r.ops.post("/api/v2/user/change-email", admin.ChangeEmailRequest{UserID: id, Email: email}).want("换邮箱", 200, "")
	}
	change("alice@new.example")
	if here.me() != "" {
		t.Error("旧登录还在")
	}
	r.wantRefused("原来的邮箱", r.newBrowser().signIn(aliceUpstream, "/slo"), "not_listed")
	newcomer := conformance.TestUser{Key: "sub-new-alice", Email: "alice@new.example", Name: "Alice"}
	if _, me := r.me(r.newBrowser().signIn(newcomer, "")); me.User.ID != id || me.Level != 1 {
		t.Errorf("用新邮箱注册：%+v", me.User)
	}
	change("alice@new.example")
	if _, me := r.me(r.newBrowser().signIn(newcomer, "")); me.User.ID != id {
		t.Errorf("让他重新注册，同一个外部账号再来：%+v", me.User)
	}
}

// 核对完、会话写进去之前管理员恰好让他重新注册：这次登录不算，浏览器拿不到登录的 Cookie，库里不留下能用的登录
func TestMembers_ResetWhileSigningIn(t *testing.T) {
	r := newExternalLoginRig(t)
	r.waitAvailable(true)
	id := r.member(aliceUpstream, 1)
	r.exec(`CREATE TRIGGER reset_now AFTER INSERT ON auth_sessions BEGIN
		DELETE FROM user_identities WHERE user_id = NEW.user_id;
		UPDATE users SET kind = 'local', registered_at = NULL, internal_id = NULL, upstream = NULL WHERE id = NEW.user_id;
	END`)
	r.wantRefused("登录期间被清掉", r.newBrowser().signIn(aliceUpstream, "/slo"), "state")
	if n := r.count(`SELECT COUNT(*) FROM auth_sessions WHERE revoked_at IS NULL`); n != 0 {
		t.Errorf("留下了 %d 条能用的登录", n)
	}
	r.exec(`DROP TRIGGER reset_now`)
	if _, me := r.me(r.newBrowser().signIn(aliceUpstream, "/slo")); me.User.ID != id {
		t.Errorf("再登录一次就重新注册上了：%+v", me.User)
	}
}

// 没让进来的人看得到用的是哪个账号：只给他这一个浏览器、只给一次；名字与邮箱不在地址里、不在日志里
func TestMembers_TellsWhichAccountOnce(t *testing.T) {
	_, logs := loggertest.CaptureExport(t)
	r := newExternalLoginRig(t)
	r.waitAvailable(true)
	refusedAs := func(who conformance.TestUser) *http.Cookie {
		t.Helper()
		b := r.newBrowser()
		resp, to := b.get(b.callbackAs(b.begin("/slo"), who))
		if address := to.String(); strings.Contains(strings.ToLower(address), "alice") {
			t.Errorf("地址里有名字或邮箱：%s", address)
		}
		for _, c := range resp.Cookies() {
			if c.Name == "atlhyper_refused_account" {
				return c
			}
		}
		return nil
	}
	ask := func(c *http.Cookie) (string, *http.Response) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, r.base+"/api/v2/auth/refused-account", nil)
		if c != nil {
			req.AddCookie(c)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var body struct{ Data json.RawMessage }
		if err := json.Unmarshal(raw, &body); err != nil || resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%v %v", err, resp.Header)
		}
		return string(body.Data), resp
	}

	told := refusedAs(aliceUpstream)
	if told == nil || !told.HttpOnly || !told.Secure || told.SameSite != http.SameSiteStrictMode || told.Path != "/api/v2/auth/refused-account" || told.MaxAge <= 0 || told.MaxAge > 600 {
		t.Fatalf("Cookie %+v", told)
	}
	who, answered := ask(told)
	if who != `{"name":"Alice","email":"alice@example.com","provider":"Google"}` {
		t.Errorf("用的账号 %s", who)
	}
	if cleared := answered.Cookies(); len(cleared) != 1 || cleared[0].MaxAge != -1 || cleared[0].Value != "" || cleared[0].Path != told.Path {
		t.Errorf("取过一次就清掉：%+v", cleared)
	}
	for _, c := range []*http.Cookie{nil, {Name: told.Name, Value: "not-base64!"}} {
		if who, _ := ask(c); who != "null" {
			t.Errorf("没有时是 null：%s", who)
		}
	}
	r.member(aliceUpstream, 1)
	if who, _ := ask(refusedAs(changed(aliceUpstream, "alice@elsewhere.example"))); who != `{"name":"Alice","email":"alice@elsewhere.example","provider":"Google"}` {
		t.Errorf("换了邮箱的，说的是这次用的那个：%s", who)
	}
	if text := logs.String(); !strings.Contains(text, "没让进来") || !strings.Contains(text, "上游的邮箱换了") || strings.Contains(text, "Alice") || strings.Contains(text, "alice@") {
		t.Errorf("日志里有名字或邮箱，或连该有的都没有：%s", text)
	}
}
