package accountcommand

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master_v2/auth/programaccess"
	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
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
	repo.Init(db, sqlite.NewDialect())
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
	_, rest, _ := strings.Cut(stdout, "设定码  ")
	code, _, _ := strings.Cut(rest, "\n")
	if !strings.Contains(stdout, "https://atlhyper.example.com/set-password#") || code == "" || !strings.Contains(stdout, "2 条登录都退出了") {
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

// 以前的登录没退出成：码照给，但不说退出了，退出码与说明都写明没做完
func TestResetPassword_SessionsKept(t *testing.T) {
	db, _, accounts := runningMaster(t)
	localaccountstest.Member(t, db, accounts, "ops", "the-forgotten-password", database.UserRoleAdmin)
	if _, err := db.Conn.Exec(`CREATE TRIGGER stuck BEFORE UPDATE ON auth_sessions BEGIN SELECT RAISE(ABORT, 'stuck'); END`); err != nil {
		t.Fatal(err)
	}
	exit, stdout, stderr := run("ops")
	if exit != exitFailed || !strings.Contains(stdout, "设定码  ") || strings.Contains(stdout, "登录都退出了") || !strings.Contains(stderr, "以前的网页登录没有退出成") {
		t.Errorf("退出码 %d\n%s\n%s", exit, stdout, stderr)
	}
}

// 他连着的外部程序也断开（另一个进程里的主控认令牌时看的是同一个库）；没断干净时码照给，退出码与说明都写明没做完
func TestResetPassword_CutsConnectedPrograms(t *testing.T) {
	db, _, accounts := runningMaster(t)
	ctx := context.Background()
	id := localaccountstest.Member(t, db, accounts, "ops", "the-forgotten-password", database.UserRoleAdmin)
	other := localaccountstest.Member(t, db, accounts, "carol", "correct horse battery", 1)
	const program, endpoint = "https://claude.ai/oauth/example", "https://atlhyper.example.com/mcp"
	running, err := programaccess.NewProgramAccess(programaccess.Config{DB: db.Conn, Users: db.User, RootKey: localaccountstest.RootKey, Enabled: true, PublicURL: "https://atlhyper.example.com"})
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
	if exit != exitFailed || !strings.Contains(stdout, "设定码  ") || strings.Contains(stdout, "也都断开了") || !strings.Contains(stderr, "可能没断干净") {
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
	expect("用外部账号登录的", exitRefused, "没有", "dana")
	expect("停用了的", exitRefused, "停用", "former")
	expect("没写账号", exitUsage, "用法")
	expect("写了选项", exitUsage, "用法", "--help")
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
