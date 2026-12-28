package atlhyper_master_v2

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/atlhyper_master_v2/gateway/handler/admin"
	"AtlHyper/common/logger/loggertest"
)

const (
	opsPassword   = "placeholder-admin-pass"
	alicePassword = "correct horse battery"
)

func withFirstAdmin(c *config.AppConfig) {
	c.Admin = config.AdminConfig{Username: "ops", Password: opsPassword}
	c.Server.ClientIPHeader = clientIPHeaderForTest
}

func newLocalRig(t *testing.T) *externalLoginRig {
	t.Helper()
	previous := config.GlobalConfig.Server.ClientIPHeader
	config.GlobalConfig.Server.ClientIPHeader = clientIPHeaderForTest // 路由读全局配置
	t.Cleanup(func() { config.GlobalConfig.Server.ClientIPHeader = previous })
	return newExternalLoginRig(t, withFirstAdmin)
}

type created struct{ Data admin.CreatedUser }
type issued struct{ Data admin.SetupCodeView }

// 真的起主控的 HTTP 服务，从头走到尾：建号 → 码 → 本人设口令 → 登录 → 改密码（别处掉线、这台留着）→ 忘了密码 → 重置 → 怀疑被盗；
// 审计里每一步都写得清是谁对谁
func TestLocalAccounts_WholeStory(t *testing.T) {
	r := newLocalRig(t)
	ops := r.tab()
	ops.login("ops", opsPassword).want("配置里的第一个管理员", 200, "")

	var made created
	resp := ops.post("/api/v2/user/register", admin.RegisterRequest{Username: "alice", DisplayName: "Alice"}).want("建号", 200, "").into(&made)
	if resp.header.Get("Cache-Control") != "no-store" || made.Data.SetupCode == nil {
		t.Fatalf("%v %s", resp.header, resp.raw)
	}
	if m := ops.members()["Alice"]; m.PasswordSet || !m.CanIssueSetupCode || m.Role != 1 {
		t.Errorf("还没设过密码：%+v", m)
	}

	alice := r.tab()
	alice.login("alice", alicePassword).want("还没设过密码", 401, "bad_credentials")
	alice.setPassword(made.Data.SetupCode, "too short").want("不合要求时不消耗码", 400, "invalid_params")
	alice.setPassword(made.Data.SetupCode, alicePassword).want("设口令", 200, "")
	if alice.me() != "Alice" || alice.device == "" {
		t.Fatalf("设好就登录进来：%q", alice.me())
	}
	r.tab().setPassword(made.Data.SetupCode, "somebody else's one").want("码只能用一次", 400, "setup_code_invalid")

	elsewhere := r.tab()
	elsewhere.login("alice", alicePassword).want("另一台", 200, "")
	change := func(current, next string) answer {
		return alice.post("/api/v2/auth/account/password", account.ChangePasswordRequest{CurrentPassword: current, NewPassword: next})
	}
	change("not it", "a brand new password").want("原密码不对也不掉线", 403, "bad_credentials")
	before := alice.access
	var changed account.PasswordSetResponse
	change(alicePassword, "a brand new password").want("改密码", 200, "").into(&changed)
	if changed.EndedSessions != 1 || changed.Data == nil || alice.me() != "Alice" || elsewhere.me() != "" || alice.access == before {
		t.Errorf("别处掉线、这台留着（换成新的一条）：%+v", changed)
	}
	alice.post("/api/v2/auth/session/refresh", nil).want("这台接着续得了", 200, "")
	elsewhere.post("/api/v2/auth/session/refresh", nil).want("别处续不了", 401, "session_expired")

	reset := func(revoke bool) *admin.SetupCodeView {
		var code issued
		ops.post("/api/v2/user/setup-code", admin.SetupCodeRequest{UserID: made.Data.UserID, RevokeNow: &revoke}).want("重置", 200, "").into(&code)
		return &code.Data
	}
	forgotten := reset(false)
	r.tab().login("alice", "a brand new password").want("忘了密码：码用掉之前旧密码照样能登", 200, "")
	alice.setPassword(forgotten, "remembered this time").want("重置之后设新的", 200, "")
	r.tab().login("alice", "a brand new password").want("旧密码不行了", 401, "bad_credentials")

	stolen := reset(true)
	if stolen.EndedSessions == 0 || alice.me() != "" {
		t.Errorf("怀疑被盗：退出他的全部登录 %+v", stolen)
	}
	r.tab().login("alice", "remembered this time").want("旧密码当场作废", 401, "bad_credentials")
	if m := ops.members()["Alice"]; m.PasswordSet {
		t.Error("收回了密码，成员页写着还没设")
	}
	alice.setPassword(stolen, "safe and sound again").want("本人凭码设新的", 200, "")

	ops.post("/api/v2/user/delete", admin.UserIDRequest{UserID: made.Data.UserID}).want("删人", 200, "")
	if alice.me() != "" {
		t.Error("删掉之后他的登录也没了")
	}

	type line struct{ who, action, resource, target string }
	seen := map[line]int{}
	for _, entry := range r.audits(17) {
		target := ""
		if entry.Target != nil {
			target = entry.Target.Name
		}
		key := line{entry.Username, entry.Action, entry.Resource, target}
		if entry.Success {
			seen[key]++
		}
	}
	for want, times := range map[line]int{
		{"ops", "login", "user", "ops"}: 1, {"ops", "create", "user", "alice"}: 1, {"alice", "use", "setup_code", "alice"}: 3,
		{"alice", "login", "user", "alice"}: 2, {"alice", "update", "password", "alice"}: 1, {"ops", "create", "setup_code", "alice"}: 2, {"ops", "delete", "user", "alice"}: 1,
	} {
		if seen[want] != times {
			t.Errorf("审计 %+v 有 %d 条，应为 %d（全部 %+v）", want, seen[want], times, seen)
		}
	}
}

// 别人把账号锁住：没登录过的地方密码对了也登不进；登录过的浏览器（带着退出登录也不删的凭据）照样登得进；管理员解锁之后都行
func TestLocalAccounts_LockedOutByOthers(t *testing.T) {
	r := newLocalRig(t)
	ops := r.tab()
	ops.login("ops", opsPassword).want("管理员", 200, "")
	var made created
	ops.post("/api/v2/user/register", admin.RegisterRequest{Username: "alice"}).into(&made)
	alice := r.tab()
	alice.setPassword(made.Data.SetupCode, alicePassword).want("设口令", 200, "")
	alice.post("/api/v2/auth/session/logout", nil).want("退出登录", 200, "")
	if alice.device == "" {
		t.Fatal("退出登录不该删掉设备凭据")
	}

	attacker := r.tab()
	attacker.from = "198.51.100.9"
	for range 9 {
		attacker.login("alice", "guess").want("猜错", 401, "bad_credentials")
	}
	attacker.login("alice", "guess")
	locked := r.tab().login("alice", alicePassword).want("没登录过的地方", 429, "account_locked")
	if locked.header.Get("Retry-After") == "" {
		t.Error("要写着等多久")
	}
	if m := ops.members()["alice"]; m.LockedUntil == "" {
		t.Errorf("成员页写着锁到什么时候：%+v", m)
	}
	alice.access = ""
	alice.login("alice", alicePassword).want("登录过的浏览器", 200, "")
	ops.post("/api/v2/user/unlock", admin.UserIDRequest{UserID: made.Data.UserID}).want("解锁", 200, "")
	r.tab().login("alice", alicePassword).want("解锁之后", 200, "")
	if m := ops.members()["alice"]; m.LockedUntil != "" {
		t.Errorf("解锁之后：%+v", m)
	}
}

// 登录很久的管理员：先要确认是本人（403，不掉线），密码填错不掉线，确认之后换成新的一条、刚才那件事做得了；旧的访问令牌不跟着变成「刚确认过」
func TestLocalAccounts_ConfirmBeforeSensitiveThings(t *testing.T) {
	r := newLocalRig(t)
	ops := r.tab()
	ops.login("ops", opsPassword).want("登录", 200, "")
	three, bot := 3, struct{ Data struct{ ID int64 } }{}
	var second created
	ops.post("/api/v2/user/register", admin.RegisterRequest{Username: "second", Role: &three}).want("另一个管理员", 200, "").into(&second)
	ops.post("/api/v2/user/update-status", map[string]any{"userId": second.Data.UserID, "status": 0}).want("停用他", 200, "")
	ops.post("/api/v2/admin/service-accounts", map[string]any{"name": "bot", "role": 2, "displayName": ""}).want("服务账号", 201, "").into(&bot)
	if _, err := r.db.Conn.Exec(`UPDATE auth_sessions SET authenticated_at = '2026-01-01T00:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	others := map[string]func(tab *webTab) answer{
		"重新启用一个管理员": func(tab *webTab) answer {
			return tab.post("/api/v2/user/update-status", map[string]any{"userId": second.Data.UserID, "status": 1})
		},
		"签服务账号的令牌": func(tab *webTab) answer {
			return tab.post(fmt.Sprintf("/api/v2/admin/service-accounts/%d/tokens", bot.Data.ID), map[string]any{"name": "prod"})
		},
	}
	for what, do := range others {
		do(ops).want("登录很久了："+what, 403, "reauth_required")
	}
	var need account.ReauthFailure
	ops.post("/api/v2/user/register", admin.RegisterRequest{Username: "alice"}).want("登录很久了", 403, "reauth_required").into(&need)
	if need.Method != "password" {
		t.Errorf("%+v", need)
	}
	ops.post("/api/v2/auth/session/confirm", account.ConfirmRequest{Password: "wrong"}).want("填错", 403, "bad_credentials")
	if ops.me() != "ops" {
		t.Fatal("填错不该掉线")
	}
	stolen := *ops // 有人拿着这个浏览器以前的访问令牌
	ops.post("/api/v2/auth/session/confirm", account.ConfirmRequest{Password: opsPassword}).want("确认", 200, "")
	ops.post("/api/v2/user/register", admin.RegisterRequest{Username: "alice"}).want("接着做刚才那件事", 200, "")
	for what, do := range others {
		if a := do(ops); a.status != 200 && a.status != 201 {
			t.Errorf("确认之后%s：%d %s", what, a.status, a.raw)
		}
	}
	stolen.post("/api/v2/user/register", admin.RegisterRequest{Username: "mallory"}).want("以前的访问令牌", 401, "session_expired")
	stolen.post("/api/v2/auth/session/refresh", nil).want("以前的刷新令牌：浏览器里已经是新的，不清 Cookie", 409, "session_replaced")
}

// 用外部账号登录的管理员：确认的办法是去那边再走一趟；回来是一条刚认证过的登录。
// 账号上记着的上游名可能是以前的（从旧版本升上来的是主机名、配置里改过名字），要去的是现在配的这一个
func TestLocalAccounts_ExternalAdminConfirmsUpstream(t *testing.T) {
	r := newLocalRig(t)
	r.waitAvailable(true)
	b := r.newBrowser()
	_, me := r.me(b.signIn(bobUpstream, ""))
	if err := r.db.User.ChangeRole(context.Background(), me.User.ID, 3); err != nil {
		t.Fatal(err)
	}
	access, _ := r.me(b.signIn(bobUpstream, ""))
	for _, statement := range []string{`UPDATE auth_sessions SET authenticated_at = '2026-01-01T00:00:00Z'`, `UPDATE users SET upstream = 'sso.example.com' WHERE kind = 'social'`} {
		if _, err := r.db.Conn.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	bob := r.tab()
	bob.access = access
	var need account.ReauthFailure
	bob.post("/api/v2/user/register", admin.RegisterRequest{Username: "alice"}).want("登录很久了", 403, "reauth_required").into(&need)
	if need.Method != "external" || need.Provider != "google" {
		t.Errorf("%+v", need)
	}
	bob.post("/api/v2/auth/session/confirm", account.ConfirmRequest{Password: "anything at all"}).want("他没有密码可交", 409, "member_protected")
	bob.post("/api/v2/auth/account/password", account.ChangePasswordRequest{CurrentPassword: "x", NewPassword: "a brand new password"}).want("也没有密码可改", 409, "member_protected")
	bob.access, _ = r.me(b.signIn(bobUpstream, "/settings/members"))
	bob.post("/api/v2/user/register", admin.RegisterRequest{Username: "alice"}).want("去那边再走一趟之后", 200, "")
}

// 服务账号的令牌进不了这些接口：它没有「什么时候认证的」
func TestLocalAccounts_ServiceTokenCannotIssueCodes(t *testing.T) {
	r := newLocalRig(t)
	ops := r.tab()
	ops.login("ops", opsPassword).want("登录", 200, "")
	var account struct{ Data struct{ ID int64 } }
	ops.post("/api/v2/admin/service-accounts", map[string]any{"name": "ci-bot", "role": 2}).into(&account)
	var token struct{ Data struct{ Token string } }
	ops.post(fmt.Sprintf("/api/v2/admin/service-accounts/%d/tokens", account.Data.ID), map[string]any{"name": "ci"}).into(&token)
	if token.Data.Token == "" {
		t.Fatal("没签出令牌")
	}
	bot := r.tab()
	bot.access = token.Data.Token
	for _, path := range []string{"/api/v2/user/register", "/api/v2/user/setup-code", "/api/v2/user/update-role", "/api/v2/auth/session/confirm"} {
		if a := bot.post(path, map[string]any{"username": "alice", "userId": 1, "role": 3, "revokeNow": true}); a.status != 401 {
			t.Errorf("%s：%d %s", path, a.status, a.raw)
		}
	}
}

// 以前各版与 v3 的库升上来：老口令（bcrypt）照样登，登过一次换成新的算法；会话、服务账号令牌都还在；第一个管理员不重建、不改口令
func TestLocalAccounts_UpgradedDatabase(t *testing.T) {
	for _, from := range []int64{110, 109, 101} {
		t.Run(fmt.Sprintf("from v%d", from), func(t *testing.T) {
			old, _ := bcrypt.GenerateFromPassword([]byte("old-pass"), bcrypt.DefaultCost)
			db := sqlitetest.UpgradeFrom(t, sqlitetest.Open(t), from, func(conn *sql.DB) {
				kind := "'local'"
				if from < 109 {
					kind = "'human'"
				}
				for _, statement := range []string{
					`INSERT INTO users (id, username, password_hash, role, status, kind, created_at, updated_at) VALUES (1, 'ops', '` + string(old) + `', 3, 1, ` + kind + `, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
					`INSERT INTO users (id, username, password_hash, role, status, kind, created_at, updated_at) VALUES (2, 'ci-bot', '!service-account-has-no-password', 1, 1, 'service', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
					`INSERT INTO auth_sessions (id, user_id, method, created_at, last_used_at, idle_expires_at, expires_at) VALUES ('s-ops', 1, 'password', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', '2099-01-01T00:00:00Z', '2099-01-01T00:00:00Z')`,
					`INSERT INTO auth_refresh_tokens (token_hash, session_id, issued_at) VALUES ('hash-of-a-token', 's-ops', '2026-12-01T00:00:00Z')`,
					`INSERT INTO api_tokens (user_id, name, token_hash, token_prefix, created_by, created_at) VALUES (2, 'ci', 'hash-ci', 'atlp_ci', 'ops', '2026-12-01T00:00:00Z')`,
				} {
					if _, err := conn.Exec(statement); err != nil {
						t.Fatalf("%s：%v", statement, err)
					}
				}
				if from == 110 { // 这一版的口令已经在身份内核的表里
					if _, err := conn.Exec(`INSERT INTO idp_local_passwords (user_id, password_hash) VALUES ('1', ?)`, string(old)); err != nil {
						t.Fatal(err)
					}
					if _, err := conn.Exec(`UPDATE users SET password_hash = '' WHERE id = 1`); err != nil {
						t.Fatal(err)
					}
				}
			})
			repo.Init(db, sqlite.NewDialect())
			r := newRigOn(t, db, withFirstAdmin)
			ops := r.tab()
			ops.login("ops", opsPassword).want("配置里的初始口令不会盖掉原来的", 401, "bad_credentials")
			ops.login("ops", "old-pass").want("老口令", 200, "")
			ops.login("ops", "old-pass").want("换过算法之后仍是它", 200, "")
			for query, want := range map[string]string{
				`SELECT substr(password_hash, 1, 10) FROM idp_local_passwords WHERE user_id = '1'`:                                                     "$argon2id$",
				`SELECT password_hash FROM users WHERE id = 1`:                                                                                         "",
				`SELECT password_hash FROM users WHERE id = 2`:                                                                                         database.ServiceAccountPasswordHash,
				`SELECT COUNT(*) FROM auth_refresh_tokens t JOIN auth_sessions s ON s.id = t.session_id WHERE s.id = 's-ops' AND s.revoked_at IS NULL`: "1",
				`SELECT COUNT(*) FROM api_tokens`:                                                                                                      "1", `SELECT COUNT(*) FROM users`: "2",
			} {
				var got string
				if err := db.Conn.QueryRow(query).Scan(&got); err != nil || got != want {
					t.Errorf("%s：%q %v，应为 %q", query, got, err, want)
				}
			}
		})
	}
}

// 走完全部流程之后，日志（本机的与导出的）、审计里都搜不到口令、设定码、设备凭据、令牌，也搜不到误填进登录名的口令；对照的那几样一定搜得到
func TestLocalAccounts_NothingSecretIsRecorded(t *testing.T) {
	exported, local := loggertest.CaptureExport(t)
	r := newLocalRig(t)
	ops := r.tab()
	ops.login("ops", opsPassword).want("登录", 200, "")
	secrets := map[string]string{"管理员的口令": opsPassword, "管理员的刷新令牌": ops.refresh, "管理员的访问令牌": ops.access, "管理员的设备凭据": ops.device}
	var made created
	ops.post("/api/v2/user/register", admin.RegisterRequest{Username: "alice", Email: "alice@example.com"}).into(&made)
	secrets["建号时的码"] = made.Data.SetupCode.Code
	alice := r.tab()
	mistyped := "Typed-Into-The-Wrong-Box-1"
	secrets["误填进登录名的口令"], secrets["误填时口令那一格"] = mistyped, "whatever-was-below"
	alice.login(mistyped, secrets["误填时口令那一格"]).want("误填", 401, "bad_credentials")
	alice.post("/api/v2/auth/setup", account.SetupRequest{Username: mistyped, Code: "AAAA-BBBB-CCCC", Password: alicePassword}).want("误填", 400, "setup_code_invalid")
	secrets["不对的码"] = "AAAA-BBBB-CCCC"
	alice.setPassword(made.Data.SetupCode, alicePassword).want("设口令", 200, "")
	secrets["口令"], secrets["设备凭据"] = alicePassword, alice.device
	alice.post("/api/v2/auth/account/password", account.ChangePasswordRequest{CurrentPassword: "not-the-current-one", NewPassword: "a brand new password"}).want("改错", 403, "bad_credentials")
	alice.post("/api/v2/auth/account/password", account.ChangePasswordRequest{CurrentPassword: alicePassword, NewPassword: "a brand new password"}).want("改", 200, "")
	secrets["填错的现在的口令"], secrets["新口令"], secrets["换过之后的设备凭据"] = "not-the-current-one", "a brand new password", alice.device
	ops.post("/api/v2/auth/session/confirm", account.ConfirmRequest{Password: "confirm-with-this"}).want("确认时填错", 403, "bad_credentials")
	secrets["确认时填错的"] = "confirm-with-this"
	for range 11 {
		r.tab().login("alice", "guess-guess-guess")
	}
	secrets["猜的"] = "guess-guess-guess"
	yes := true
	var code issued
	ops.post("/api/v2/user/setup-code", admin.SetupCodeRequest{UserID: made.Data.UserID, RevokeNow: &yes}).into(&code)
	secrets["重置的码"] = code.Data.Code
	ops.post("/api/v2/user/unlock", admin.UserIDRequest{UserID: made.Data.UserID}).want("解锁", 200, "")
	ops.post("/api/v2/user/delete", admin.UserIDRequest{UserID: made.Data.UserID}).want("删人", 200, "")

	var audit strings.Builder
	for _, entry := range r.audits(22) {
		fmt.Fprintf(&audit, "%+v %+v\n", *entry, entry.Target)
	}
	recorded := map[string]string{"本机日志": local.String(), "导出的日志": fmt.Sprintf("%+v", exported.Records()), "审计": audit.String()}
	for where, markers := range map[string][]string{
		"本机日志":  {"login.denied", "login.locked", "setup_code.issued", "setup_code.accepted", "password.changed", "account.unlocked", "actor_id="},
		"导出的日志": {"login.denied", "setup_code.issued"},
		"审计":    {"/api/v2/auth/setup", "/api/v2/user/setup-code", "alice", "account_locked", "bad_credentials"},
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
			if strings.Contains(strings.ToLower(text), strings.ToLower(secret)) {
				t.Errorf("%s里有%s", where, what)
			}
		}
	}
}

// 别的网站的页面替人登录不了；没有浏览器的客户端照常
func TestLocalAccounts_CrossSiteLoginRefused(t *testing.T) {
	r := newLocalRig(t)
	for name, c := range map[string]struct {
		site string
		want int
	}{"别的网站": {"cross-site", 403}, "同一个域名下别的站": {"same-site", 403}, "本站": {"same-origin", 200}, "不是浏览器": {"", 200}} {
		w := r.tab()
		status := w.sendAs(c.site, "/api/v2/user/login", `{"username":"ops","password":"`+opsPassword+`"}`)
		if status != c.want {
			t.Errorf("%s：%d，应为 %d", name, status, c.want)
		}
	}
}

// 内核的表结构版本不够（升了内核而没加迁移）就不启动，不等到有人登录才报错；对照：版本够时同一套参数装得起来
func TestLocalAccounts_OldKernelSchemaStopsStartup(t *testing.T) {
	r := newLocalRig(t)
	sessions := session.NewSessionManager(session.Config{}, r.db.AuthSessions)
	if _, err := newLocalAccounts(t.Context(), r.config, r.db, sessions, r.programs); err != nil {
		t.Fatalf("版本够：%v", err)
	}
	if _, err := r.db.Conn.Exec(`DELETE FROM idp_schema_versions`); err != nil {
		t.Fatal(err)
	}
	if _, err := newLocalAccounts(t.Context(), r.config, r.db, sessions, r.programs); err == nil {
		t.Error("版本不够应当起不来")
	}
}
