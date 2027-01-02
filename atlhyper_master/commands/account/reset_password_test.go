package account

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master/auth/localaccounts"
	"AtlHyper/atlhyper_master/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master/auth/membership"
	"AtlHyper/atlhyper_master/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/common/logger/loggertest"
)

func run(args ...string) (exit int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	exit = Run(args, &out, &errOut)
	return exit, out.String(), errOut.String()
}

// runningMaster 正开着的主控：它的库、会话与本地账号；环境变量指着同一个库、同一把根密钥
func runningMaster(t *testing.T) (*database.DB, *session.Manager, *localaccounts.LocalAccounts) {
	t.Helper()
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); strings.HasPrefix(name, "MASTER_") {
			t.Setenv(name, "")
		}
	}
	path := filepath.Join(t.TempDir(), "master.db")
	db := sqlitetest.OpenAt(t, path)
	repo.Init(db, db.Engine.Dialect())
	sessions := session.NewSessionManager(session.Config{Secret: "command-test-secret-placeholder", AccessTTL: time.Hour, IdleTimeout: time.Hour, MaxLifetime: time.Hour}, db.AuthSessions)
	accounts := localaccountstest.New(t, db, sessions)
	t.Setenv("MASTER_DB_PATH", path)
	t.Setenv("MASTER_ENCRYPTION_KEY", localaccountstest.RootKey)
	t.Setenv("MASTER_PUBLIC_URL", "https://atlhyper.example.com")
	return db, sessions, accounts
}

// 主控开着时给管理员自己发：旧口令当场作废、登录退出；码只在标准输出，不进日志；正开着的主控认得它；审计记着给谁、从命令行来
func TestResetPassword_WhileTheMasterRuns(t *testing.T) {
	_, local := loggertest.CaptureExport(t)
	db, sessions, accounts := runningMaster(t)
	ctx := context.Background()
	localaccountstest.Member(t, db, accounts, "ops", "the-forgotten-password", database.UserRoleAdmin)
	in, err := accounts.SignIn(ctx, "ops", "the-forgotten-password", localaccounts.Client{})
	if err != nil {
		t.Fatal(err)
	}
	exit, stdout, stderr := run("ops")
	if exit != 0 || stderr != "" {
		t.Fatalf("退出码 %d\n%s\n%s", exit, stdout, stderr)
	}
	name, code := linkIn(t, stdout)
	if name != "ops" || !strings.Contains(stdout, "旧密码已经作废") || !strings.Contains(stdout, "2 条登录都退出了") {
		t.Fatalf("%s", stdout)
	}
	if strings.Contains(local.String(), code) {
		t.Error("码进了日志")
	}
	if _, err := sessions.VerifyAccessToken(ctx, in.Tokens.AccessToken); err == nil {
		t.Error("登录没退出")
	}
	if _, err := accounts.SignIn(ctx, "ops", "the-forgotten-password", localaccounts.Client{}); localaccount.CodeOf(err) != localaccount.CodeInvalidCredentials {
		t.Errorf("旧口令：%v", err)
	}
	if set, err := accounts.AcceptSetupCode(ctx, "ops", code, "a brand new password", localaccounts.Client{}); err != nil || set.SignedIn == nil {
		t.Errorf("正开着的主控应当认得这个码：%v", err)
	}
	logs, err := db.Audit.List(ctx, database.AuditQueryOpts{Limit: 10})
	if err != nil || len(logs) != 1 || logs[0].Source != "cli" || logs[0].Resource != "setup_code" || !logs[0].Success || logs[0].Target == nil || logs[0].Target.Name != "ops" {
		t.Errorf("审计 %+v %v", logs, err)
	}
}

// linkIn 命令打出来的链接里的登录名与码
func linkIn(t *testing.T, stdout string) (name, code string) {
	t.Helper()
	_, rest, found := strings.Cut(stdout, "https://atlhyper.example.com/set-password#")
	fragment, _, _ := strings.Cut(rest, "\n")
	values, err := url.ParseQuery(fragment)
	if !found || err != nil || values.Get("code") == "" {
		t.Fatalf("没有链接：%s", stdout)
	}
	return values.Get("username"), values.Get("code")
}

// 以前的登录没退出成：链接照给，但不说退出了，退出码与说明都写明没做完
func TestResetPassword_SessionsKept(t *testing.T) {
	db, _, accounts := runningMaster(t)
	localaccountstest.Member(t, db, accounts, "ops", "the-forgotten-password", database.UserRoleAdmin)
	if _, err := db.Conn.Exec(`CREATE TRIGGER stuck BEFORE UPDATE ON auth_sessions BEGIN SELECT RAISE(ABORT, 'stuck'); END`); err != nil {
		t.Fatal(err)
	}
	exit, stdout, stderr := run("ops")
	if exit != exitFailed || !strings.Contains(stdout, "/set-password#") || strings.Contains(stdout, "登录都退出了") || !strings.Contains(stderr, "以前的网页登录没有退出成") {
		t.Errorf("退出码 %d\n%s\n%s", exit, stdout, stderr)
	}
}

// 他连着的外部程序也断开（另一个进程里的主控认令牌时看的是同一个库）；没断干净时链接照给，退出码与说明都写明没做完
func TestResetPassword_CutsConnectedPrograms(t *testing.T) {
	db, _, accounts := runningMaster(t)
	ctx := context.Background()
	id := localaccountstest.Member(t, db, accounts, "ops", "the-forgotten-password", database.UserRoleAdmin)
	other := localaccountstest.Member(t, db, accounts, "carol", "correct horse battery", 1)
	const program, endpoint = "https://claude.ai/oauth/example", "https://atlhyper.example.com/mcp"
	running, err := programaccess.NewProgramAccess(programaccess.Config{DB: db.Conn, Dialect: db.Engine.KernelDialects().ProgramAccess, Users: db.User, Waiting: db.MCPRequests, RootKey: localaccountstest.RootKey, Enabled: true, PublicURL: "https://atlhyper.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	for _, user := range []int64{id, other} {
		if _, err := db.Conn.Exec(`INSERT INTO idp_mcp_consents (user_id, client_id, resource, scope, created_at) VALUES (?, ?, ?, 'read', ?)`, fmt.Sprint(user), program, endpoint, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Conn.Exec(`INSERT INTO idp_mcp_refresh_tokens (token_hash, family_id, user_id, client_id, scope, expires_at, family_started_at, resource, access_hash, access_scope, access_issued_at, access_expires_at)
			VALUES (?, ?, ?, ?, 'read', ?, ?, ?, ?, 'read', ?, ?)`, fmt.Sprint("r", user), fmt.Sprint("f", user), fmt.Sprint(user), program, now+3600, now, endpoint, fmt.Sprint("a", user), now, now+3600); err != nil {
			t.Fatal(err)
		}
	}
	connected := func(user int64) (programs int, tokens string) {
		list, err := running.Connections(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Conn.QueryRow(`SELECT (expires_at > 0) || '/' || (access_expires_at > 0) FROM idp_mcp_refresh_tokens WHERE user_id = ?`, fmt.Sprint(user)).Scan(&tokens); err != nil {
			t.Fatal(err)
		}
		return len(list), tokens
	}
	if n, tokens := connected(id); n != 1 || tokens != "1/1" {
		t.Fatalf("对照：%d %s", n, tokens)
	}
	if exit, stdout, stderr := run("ops"); exit != 0 || !strings.Contains(stdout, "外部程序（经 MCP）也都断开了") {
		t.Fatalf("退出码 %d\n%s\n%s", exit, stdout, stderr)
	}
	if n, tokens := connected(id); n != 0 || tokens != "0/0" {
		t.Errorf("还连着：%d %s", n, tokens)
	}
	if n, tokens := connected(other); n != 1 || tokens != "1/1" {
		t.Errorf("别人的不该动：%d %s", n, tokens)
	}
	if _, err := db.Conn.Exec(`ALTER TABLE idp_mcp_consents RENAME TO idp_mcp_consents_gone`); err != nil {
		t.Fatal(err)
	}
	exit, stdout, stderr := run("ops")
	if exit != exitFailed || !strings.Contains(stdout, "/set-password#") || strings.Contains(stdout, "也都断开了") || !strings.Contains(stderr, "可能没断干净") {
		t.Errorf("退出码 %d\n%s\n%s", exit, stdout, stderr)
	}
}

// 做不了的说清为什么，什么都不动
func TestResetPassword_Refuses(t *testing.T) {
	db, _, accounts := runningMaster(t)
	ctx := context.Background()
	id := localaccountstest.Member(t, db, accounts, "former", "correct horse battery", 1)
	if err := db.User.ChangeStatus(ctx, id, database.UserStatusDisabled); err != nil {
		t.Fatal(err)
	}
	dana := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "dana"})
	if _, err := db.Conn.Exec(`UPDATE users SET username = 'dana' WHERE id = ?`, dana); err != nil { // 以前建的第三方账号有账号名
		t.Fatal(err)
	}
	expect := func(what string, wantExit int, want string, args ...string) {
		t.Helper()
		exit, stdout, stderr := run(args...)
		if exit != wantExit || !strings.Contains(stderr, want) || stdout != "" {
			t.Errorf("%s：退出码 %d，%s%s", what, exit, stdout, stderr)
		}
	}
	expect("没有这个账号", exitRefused, "没有", "nobody")
	expect("用外部账号登录的", exitRefused, "--switch-to-password", "dana")
	expect("用外部账号登录的，写邮箱", exitRefused, "google", "dana@example.com")
	if u, err := db.User.GetByID(ctx, dana); err != nil || u.Kind != database.UserKindSocial {
		t.Errorf("没加参数就动了他：%+v %v", u, err)
	}
	if err := db.User.ChangeStatus(ctx, dana, database.UserStatusDisabled); err != nil {
		t.Fatal(err)
	}
	expect("用外部账号登录、又停用了的", exitRefused, "停用", "dana", switchFlag)
	if u, err := db.User.GetByID(ctx, dana); err != nil || u.Kind != database.UserKindSocial {
		t.Errorf("停用着的也动了：%+v %v", u, err)
	}
	expect("停用了的", exitRefused, "停用", "former")
	expect("没写账号", exitUsage, "用法")
	expect("写了别的选项", exitUsage, "用法", "--help")
	expect("只写了选项", exitUsage, "用法", switchFlag)
	expect("写了两个人", exitUsage, "用法", "former", "dana")
	if _, err := db.Conn.Exec(`UPDATE goose_db_version SET version_id = 9999 WHERE version_id = (SELECT MAX(version_id) FROM goose_db_version)`); err != nil {
		t.Fatal(err)
	}
	expect("库比程序新", exitRefused, "表结构", "former")
	t.Setenv("MASTER_ENCRYPTION_KEY", "")
	expect("没有根密钥", exitUsage, "MASTER_ENCRYPTION_KEY", "former")
	t.Setenv("MASTER_ENCRYPTION_KEY", localaccountstest.RootKey)
	missing := filepath.Join(t.TempDir(), "none.db")
	t.Setenv("MASTER_DB_PATH", missing)
	expect("没有库", exitRefused, "没有主控的库", "former")
	if _, err := os.Stat(missing); err == nil {
		t.Error("不该顺手建一个空库")
	}
}

// 唯一的管理员只有外部账号、那边登不上了：加上参数，改成用密码登录，给一条链接。旧登录与外部身份都不再认，等级、名字、邮箱都在；
// 没设好密码之前那个外部账号也占不回来
func TestResetPassword_SwitchFromExternal(t *testing.T) {
	db, sessions, accounts := runningMaster(t)
	ctx := context.Background()
	id := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "alice", Name: "Alice", Role: database.UserRoleAdmin})
	user, err := db.User.GetByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	in, err := sessions.Start(ctx, user, session.SignIn{Method: database.AuthMethodOIDC, Upstream: "google"})
	if err != nil {
		t.Fatal(err)
	}
	exit, stdout, stderr := run("Alice@example.com", switchFlag)
	if exit != 0 || stderr != "" || !strings.Contains(stdout, "不能再用 google 登录") {
		t.Fatalf("退出码 %d\n%s\n%s", exit, stdout, stderr)
	}
	if _, err := sessions.VerifyAccessToken(ctx, in.AccessToken); err == nil {
		t.Error("旧登录没退出")
	}
	if _, found, err := db.UserIdentity.FindUserID(ctx, "https://id.example.com", "alice"); found || err != nil {
		t.Errorf("外部身份还认：%v", err)
	}
	roster := membership.NewMembership(db.Members)
	err = roster.InTx(ctx, func(on database.Queryer) error {
		return roster.RegisterExternal(ctx, on, "alice@example.com", &database.SocialUser{InternalID: "again", Upstream: "google"}, &database.SocialIdentity{Issuer: "https://id.example.com", Subject: "alice"})
	})
	if err == nil {
		t.Error("外部账号又占回来了")
	}
	name, code := linkIn(t, stdout)
	set, err := accounts.AcceptSetupCode(ctx, name, code, "a brand new password", localaccounts.Client{})
	if err != nil || set.SignedIn == nil || name != "alice@example.com" {
		t.Fatalf("凭链接设密码（%s）：%+v %v", name, set, err)
	}
	if u := set.SignedIn.Tokens.User; u.ID != id || u.Role != database.UserRoleAdmin || u.DisplayName != "Alice" || u.Kind != database.UserKindLocal {
		t.Errorf("还该是他：%+v", u)
	}
	logs, err := db.Audit.List(ctx, database.AuditQueryOpts{Limit: 10})
	if err != nil || len(logs) != 2 || logs[0].Source != "cli" || logs[1].Source != "cli" || logs[0].Resource == logs[1].Resource {
		t.Errorf("改登录方式与给链接各记一条：%+v %v", logs, err)
	}
	if exit, stdout, stderr = run("alice@example.com", switchFlag); exit != 0 || strings.Contains(stdout, "google") {
		t.Errorf("本来就用密码登录的，加不加参数一样：%d %s%s", exit, stdout, stderr)
	}
}

// 上游没给过邮箱、也没有账号名的（有名单之前注册的）：成员页上只有编号，照编号找；改成用密码登录时给他起一个账号名，不然没有东西可填
func TestResetPassword_ByNumber(t *testing.T) {
	db, _, accounts := runningMaster(t)
	ctx := context.Background()
	id := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "alice", Role: database.UserRoleAdmin})
	if _, err := db.Conn.Exec(`UPDATE users SET email = NULL, upstream_email = NULL WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	number := fmt.Sprintf("#%d", id)
	if exit, _, stderr := run(number); exit != exitRefused || !strings.Contains(stderr, "由另一个管理员先把他降级") {
		t.Errorf("没有明说改登录方式：%d %s", exit, stderr)
	}
	exit, stdout, stderr := run(number, switchFlag)
	if exit != 0 {
		t.Fatalf("%d %s", exit, stderr)
	}
	name, code := linkIn(t, stdout)
	if want := fmt.Sprintf("user-%d", id); name != want {
		t.Errorf("账号名 %q，应为 %q", name, want)
	}
	if _, err := accounts.AcceptSetupCode(ctx, name, code, "a brand new password", localaccounts.Client{}); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.SignIn(ctx, name, "a brand new password", localaccounts.Client{}); err != nil {
		t.Error(err)
	}
	for _, nobody := range []string{"#999", "#0", "#x", "#"} {
		if exit, _, stderr := run(nobody); exit != exitRefused || !strings.Contains(stderr, "没有") {
			t.Errorf("%s：%d %s", nobody, exit, stderr)
		}
	}
	var bot int64
	if err := db.ServiceAccount.Create(ctx, &database.User{Username: "ci-bot", Status: 1}); err != nil {
		t.Fatal(err)
	}
	if err := db.Conn.QueryRow(`SELECT id FROM users WHERE username = 'ci-bot'`).Scan(&bot); err != nil {
		t.Fatal(err)
	}
	if exit, _, _ := run(fmt.Sprintf("#%d", bot)); exit != exitRefused {
		t.Errorf("服务账号不算：%d", exit)
	}
}

// 名单上还没注册的、邮箱从没证明过的，写邮箱也认
func TestResetPassword_ByEmail(t *testing.T) {
	db, _, accounts := runningMaster(t)
	ctx := context.Background()
	id := localaccountstest.Member(t, db, accounts, "carol", "correct horse battery", 1)
	if err := db.LocalAccount.SetEmail(ctx, id, "carol@example.com", false); err != nil {
		t.Fatal(err)
	}
	membershiptest.Listed(t, db, "new@example.com", 1)
	for email, want := range map[string]string{"carol@example.com": "carol", "new@example.com": "new@example.com"} {
		exit, stdout, stderr := run(email)
		if name, _ := linkIn(t, stdout); exit != 0 || name != want {
			t.Errorf("%s：%d %q %s", email, exit, name, stderr)
		}
	}
	// 有账号名的凭链接设好之后用账号名登录；邮箱没有证明过，等他自己确认
	_, stdout, _ := run("carol")
	name, code := linkIn(t, stdout)
	if _, err := accounts.AcceptSetupCode(ctx, name, code, "a brand new password", localaccounts.Client{}); err != nil {
		t.Fatal(err)
	}
	for login, want := range map[string]bool{"carol": true, "Carol@example.com": false} {
		if _, err := accounts.SignIn(ctx, login, "a brand new password", localaccounts.Client{}); (err == nil) != want {
			t.Errorf("用 %s 登录：%v", login, err)
		}
	}
	if _, stdout, _ := run("new@example.com"); strings.Contains(stdout, "旧密码") {
		t.Errorf("他还没设过密码：%s", stdout)
	}
}

func init() { databasetest.RegisterElsewhere() }

// 库是哪一种与主控看同一个 MASTER_DB_TYPE：没登记的按配置不对退出、指出变量名，不给链接；没配时照默认的
func TestResetPassword_DatabaseType(t *testing.T) {
	db, _, accounts := runningMaster(t)
	localaccountstest.Member(t, db, accounts, "ops", "the-forgotten-password", database.UserRoleAdmin)
	t.Setenv("MASTER_DB_TYPE", "no-such-database")
	exit, stdout, stderr := run("ops")
	if exit != exitUsage || stdout != "" || !strings.Contains(stderr, "MASTER_DB_TYPE: unsupported database type: no-such-database") {
		t.Errorf("退出码 %d\n%s\n%s", exit, stdout, stderr)
	}
	if _, err := accounts.SignIn(context.Background(), "ops", "the-forgotten-password", localaccounts.Client{}); err != nil {
		t.Errorf("什么都没做，原来的密码应照旧：%v", err)
	}
	// 不在本机文件里的那种：连接地址没填按配置不对退出；填了就连到那里，不看 MASTER_DB_PATH 有没有文件
	path := os.Getenv("MASTER_DB_PATH")
	t.Setenv("MASTER_DB_TYPE", databasetest.ElsewhereKind)
	if exit, _, stderr := run("ops"); exit != exitUsage || !strings.Contains(stderr, "MASTER_DB_DSN: 没有填") {
		t.Errorf("没填连接地址：退出码 %d\n%s", exit, stderr)
	}
	t.Setenv("MASTER_DB_PATH", filepath.Join(t.TempDir(), "none.db"))
	t.Setenv("MASTER_DB_DSN", "tester:"+databasetest.ElsewherePassword+"@nowhere")
	if exit, stdout, stderr := run("ops"); exit != exitFailed || strings.Contains(stdout+stderr, databasetest.ElsewherePassword) || !strings.Contains(stderr, "连不上") {
		t.Errorf("连不上：退出码 %d\n%s%s", exit, stdout, stderr)
	}
	t.Setenv("MASTER_DB_DSN", databasetest.ElsewhereDSN(path))
	if exit, _, stderr := run("ops"); exit != exitOK {
		t.Errorf("填了连接地址：退出码 %d\n%s", exit, stderr)
	}
	t.Setenv("MASTER_DB_PATH", path)
	t.Setenv("MASTER_DB_DSN", "")

	for _, kind := range []string{"", "sqlite"} {
		t.Setenv("MASTER_DB_TYPE", kind)
		if exit, _, stderr := run("ops"); exit != exitOK {
			t.Errorf("%q：退出码 %d\n%s", kind, exit, stderr)
		}
	}
	if err := os.Unsetenv("MASTER_DB_TYPE"); err != nil { // t.Setenv 在测试结束时放回原来的值
		t.Fatal(err)
	}
	if exit, _, stderr := run("ops"); exit != exitOK {
		t.Errorf("没配：退出码 %d\n%s", exit, stderr)
	}
}
