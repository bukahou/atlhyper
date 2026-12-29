package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"AtlHyper/common/logger/loggertest"
)

// membersVersion 人的账号就是成员名单的那一版（重建 users）
const membersVersion = 114

// openBeforeMembers 上一版的库，几种账号与挂在它们下面的都有：本地 alice（设过口令）、本地 eve（没设过，编号 4）、
// 经外部身份的 bob 与 dana、服务账号 ci-bot；编号最大的 9 号删掉了
func openBeforeMembers(t *testing.T) *sql.DB {
	t.Helper()
	db, _ := openLikeMaster(t, accountsVersion-1)
	seedOldAccounts(t, db)
	if err := applyUpTo(t, db, membersVersion-1); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO users (id, kind, username, password_hash, email, role, status, created_at, updated_at) VALUES (4, 'local', 'eve', '', 'Eve@Example.com', 2, 1, '2026-12-01T00:00:00Z', '2026-12-02T00:00:00Z')`,
		`INSERT INTO idp_mcp_consents (user_id, client_id, created_at) VALUES ('2', 'https://claude.ai/oauth/web', 1764547200)`)
	return db
}

// applyUpTo 像主控启动时那样升到第 version 版：重建 users 的几份各自在不检查外键的连接上执行
func applyUpTo(t *testing.T, db *sql.DB, version int64) error {
	t.Helper()
	provider, err := newMigrationProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	return applyMigrationsUpTo(context.Background(), db, provider, version)
}

const memberRows = `SELECT id || ' ' || kind || ' ' || COALESCE(username, '-') || ' ' || COALESCE(email, '-') || ' ' || role || ' ' || status || ' ' || COALESCE(registered_at, '还没注册') FROM users ORDER BY id`

// 上一版的已有库：已有的人一个不少，等级、状态、口令、登录、外部身份、连着的程序都在，当时就算注册过（取建号时间）；
// 没设过口令的本地账号算还没注册；删过的最大编号不再给别人；升级之后照样检查外键
func TestMigrateMembers_KeepsEverything(t *testing.T) {
	t.Parallel()
	db := openBeforeMembers(t)
	mustExec(t, db, `UPDATE users SET email = 'eve@example.com' WHERE id = 4`) // 小写的：升级前后逐字节比
	before, consents := dumpAll(t, db), dump(t, db, `SELECT * FROM idp_mcp_consents`)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	wantSameContent(t, before, dumpAll(t, db))
	if after := dump(t, db, `SELECT * FROM idp_mcp_consents`); after != consents {
		t.Errorf("连着的程序变了：%s", after)
	}
	const born = "2026-12-01T00:00:00Z"
	if got, want := dump(t, db, memberRows), fmt.Sprintf("[{1 local alice alice@example.com 1 1 %[1]s true}]\n[{2 social bob bob@example.com 2 0 %[1]s true}]\n"+
		"[{3 service ci-bot ci-bot@example.com 3 1 还没注册 true}]\n[{4 local eve eve@example.com 2 1 还没注册 true}]\n[{5 social dana dana@example.com 1 1 %[1]s true}]\n", born); got != want {
		t.Errorf("得到\n%s应为\n%s", got, want)
	}
	if got := dump(t, db, `SELECT id, upstream_email FROM users WHERE upstream_email IS NOT NULL ORDER BY id`); got != "[{2 true} {bob@example.com true}]\n[{5 true} {dana@example.com true}]\n" {
		t.Errorf("上游给的邮箱 %s", got)
	}
	mustExec(t, db, `INSERT INTO users (kind, email, password_hash, created_at, updated_at) VALUES ('local', 'new@example.com', '', '', '')`)
	if id := scalar(t, db, `SELECT id FROM users WHERE email = 'new@example.com'`); id != "10" {
		t.Errorf("新加的人拿到编号 %s，应为 10（9 是删掉的人的）", id)
	}
	mustExec(t, db, `DELETE FROM users WHERE id = 1`)
	if n := scalar(t, db, `SELECT COUNT(*) FROM auth_sessions WHERE user_id = 1`); n != "0" {
		t.Errorf("删掉账号之后还留着 %s 条登录", n)
	}
	if got := schemaVersion(t, db); got != latestVersion(t) {
		t.Errorf("版本 %d", got)
	}
}

// 两个账号同一个邮箱（大小写、两头的空白不算不同）：不合并、不删人；外部账号的留着，都是同一种的看启用着没有、
// 最近登录过没有，都一样的先建的留着。让出来的写一行日志，只写编号
func TestMigrateMembers_SharedEmails(t *testing.T) {
	db := openBeforeMembers(t)
	mustExec(t, db,
		`UPDATE users SET email = ' Dana@Example.com' WHERE id = 1`, // 本地账号先建，外部账号后建
		`INSERT INTO users (id, kind, username, password_hash, email, email_verified, status, created_at, updated_at) VALUES (6, 'local', 'eve2', '', 'eve@example.com', 1, 1, '2026-12-05T00:00:00Z', '')`,
		`INSERT INTO users (id, kind, password_hash, email, status, created_at, updated_at) VALUES (7, 'social', '', 'BOB@example.com', 1, '2026-12-05T00:00:00Z', '')`, // 2 号 bob 停用着
		`INSERT INTO users (id, kind, username, password_hash, email, status, created_at, updated_at) VALUES (8, 'local', 'blank', '', '  ', 1, '2026-12-05T00:00:00Z', '')`,
		// 同一个人的四个外部账号：早就不用的、正在用的、批准之后没登录过的、停用了的
		`INSERT INTO users (id, kind, password_hash, email, status, created_at, updated_at, last_login_at) VALUES (31, 'social', '', 'lin@example.com', 1, '2026-01-01T00:00:00Z', '', '2026-06-01T00:00:00Z')`,
		`INSERT INTO users (id, kind, password_hash, email, status, created_at, updated_at, last_login_at) VALUES (32, 'social', '', 'Lin@example.com', 1, '2026-12-05T00:00:00Z', '', '2026-12-28T00:00:00Z')`,
		`INSERT INTO users (id, kind, password_hash, email, status, created_at, updated_at) VALUES (33, 'social', '', 'lin@example.com', 1, '2025-12-01T00:00:00Z', '')`,
		`INSERT INTO users (id, kind, password_hash, email, status, created_at, updated_at, last_login_at) VALUES (34, 'social', '', 'lin@example.com', 0, '2025-12-01T00:00:00Z', '', '2026-12-29T00:00:00Z')`)
	before := dump(t, db, `SELECT id, kind, username, role, status FROM users ORDER BY id`)
	sessions, identities := dump(t, db, `SELECT * FROM auth_sessions ORDER BY id`), dump(t, db, `SELECT * FROM user_identities ORDER BY id`)
	_, logs := loggertest.CaptureExport(t)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	if after := dump(t, db, `SELECT id, kind, username, role, status FROM users ORDER BY id`); after != before {
		t.Errorf("之前：\n%s之后：\n%s", before, after)
	}
	if dump(t, db, `SELECT * FROM auth_sessions ORDER BY id`) != sessions || dump(t, db, `SELECT * FROM user_identities ORDER BY id`) != identities {
		t.Error("登录或外部身份变了")
	}
	if got := scalar(t, db, `SELECT group_concat(id || '=' || COALESCE(email, '-'), ' ') FROM (SELECT * FROM users WHERE kind <> 'service' ORDER BY id)`); got !=
		"1=- 2=- 4=eve@example.com 5=dana@example.com 6=- 7=bob@example.com 8=- 31=- 32=lin@example.com 33=- 34=-" {
		t.Errorf("邮箱归谁：%s", got)
	}
	if got := scalar(t, db, `SELECT upstream_email FROM users WHERE id = 7`); got != "BOB@example.com" {
		t.Errorf("上游给的邮箱照原样留着：%q", got)
	}
	if text := logs.String(); !strings.Contains(text, "user_ids=\"[1 2 6 31 33 34]\"") || strings.Contains(strings.ToLower(text), "dana@") {
		t.Errorf("日志要写明让出邮箱的是哪几个编号，不写邮箱：%s", text)
	}
}

// 预先批准的邮箱搬成还没注册的行；等批准的、没有通过的连同外部身份删掉；名单里的邮箱已经有人用着的不另加一行
func TestMigrateMembers_ApplicantsAndPreapproved(t *testing.T) {
	db := openBeforeMembers(t)
	preapproved := func(email string, role int) string {
		return fmt.Sprintf(`INSERT INTO preapproved_emails (email, role, added_by_id, added_by, created_at) VALUES ('%s', %d, 1, 'alice', '2026-12-20T00:00:00Z')`, email, role)
	}
	mustExec(t, db,
		`INSERT INTO users (id, kind, password_hash, email, status, role, created_at, updated_at) VALUES (20, 'social', '', 'waiting@example.com', 2, 0, '2026-12-28T00:00:00Z', '')`,
		`INSERT INTO users (id, kind, password_hash, email, status, role, created_at, updated_at) VALUES (21, 'social', '', 'rejected@example.com', 3, 0, '2026-12-28T00:00:00Z', '')`,
		`INSERT INTO user_identities (user_id, issuer, subject, created_at) VALUES (20, 'https://id.example.com/', 'sub-w', ''), (21, 'https://id.example.com/', 'sub-r', '')`,
		`INSERT INTO auth_sessions (id, user_id, method, created_at, last_used_at, idle_expires_at, expires_at) VALUES ('s-w', 20, 'oidc', '', '', '', '')`,
		`INSERT INTO auth_refresh_tokens (token_hash, session_id, issued_at) VALUES ('t-w', 's-w', '')`,
		preapproved("waiting@example.com", 1), preapproved("carol@example.com", 3), preapproved("alice@example.com", 2))
	_, logs := loggertest.CaptureExport(t)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	if text := logs.String(); !strings.Contains(text, "count=1") || strings.Contains(text, "alice@") {
		t.Errorf("日志要写明有几个预先批准的没有搬（已经是成员了），不写邮箱：%s", text)
	}
	if got := scalar(t, db, `SELECT group_concat(id || ' ' || kind || ' ' || email || ' ' || role || ' ' || status || ' ' || added_by_id || ' ' || added_by || ' ' || created_at, '; ')
		FROM (SELECT * FROM users WHERE added_by IS NOT NULL ORDER BY id)`); got !=
		"22 local carol@example.com 3 1 1 alice 2026-12-20T00:00:00Z; 23 local waiting@example.com 1 1 1 alice 2026-12-20T00:00:00Z" {
		t.Errorf("从名单搬过来的：%s", got)
	}
	for query, want := range map[string]string{
		`SELECT COUNT(*) FROM users WHERE added_by IS NOT NULL AND (registered_at IS NOT NULL OR username IS NOT NULL)`:                              "0",
		`SELECT COUNT(*) FROM users WHERE id IN (20, 21)`:                                                                                            "0",
		`SELECT COUNT(*) FROM user_identities WHERE user_id IN (20, 21)`:                                                                             "0",
		`SELECT (SELECT COUNT(*) FROM auth_sessions WHERE id = 's-w') + (SELECT COUNT(*) FROM auth_refresh_tokens WHERE token_hash = 't-w')`:         "0",
		`SELECT COUNT(*) FROM users WHERE id < 10`:                                                                                                   "5",
		`SELECT COUNT(*) FROM users WHERE email = 'alice@example.com'`:                                                                               "1",
		`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('preapproved_emails', 'users_rebuilt') OR (name = 'users' AND sql LIKE '%last_attempt%')`: "0",
	} {
		if got := scalar(t, db, query); got != want {
			t.Errorf("%s = %s，应为 %s", query, got, want)
		}
	}
}

// 新的约束：人的邮箱不重复（服务账号不算）；本地账号可以没有账号名，但总要有一样认得出他的；状态只有两种
func TestMigrateMembers_Constraints(t *testing.T) {
	t.Parallel()
	db := openLatestTestDB(t)
	insert := func(columns, values string) error {
		_, err := db.Exec(`INSERT INTO users (password_hash, created_at, updated_at, ` + columns + `) VALUES ('', '', '', ` + values + `)`)
		return err
	}
	for _, ok := range [][2]string{
		{"kind, email", "'local', 'a@example.com'"}, {"kind, username", "'local', 'bob'"}, {"kind", "'social'"},
		{"kind, username, email", "'service', 'bot', 'a@example.com'"}, {"kind, username, email", "'service', 'bot2', 'a@example.com'"},
	} {
		if err := insert(ok[0], ok[1]); err != nil {
			t.Errorf("(%s) = (%s)：%v", ok[0], ok[1], err)
		}
	}
	for _, bad := range [][2]string{
		{"kind", "'local'"}, {"kind, email", "'service', 'b@example.com'"}, {"kind, email", "'social', 'a@example.com'"}, {"kind, email", "'local', 'a@example.com'"},
		{"kind, status", "'social', 2"}, {"kind, email, internal_id", "'local', 'c@example.com', 'k'"},
	} {
		if err := insert(bad[0], bad[1]); err == nil {
			t.Errorf("(%s) = (%s) 应建不出来", bad[0], bad[1])
		}
	}
}

// 在检查着外键的连接上直接跑：开头就停下，什么都没动（不然登录会被级联清空）
func TestMigrateMembers_RefusesWhileCheckingForeignKeys(t *testing.T) {
	t.Parallel()
	db := openBeforeMembers(t)
	before := dumpAll(t, db)
	provider, err := newMigrationProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(context.Background(), membersVersion); err == nil {
		t.Error("检查着外键时应失败")
	}
	wantSameContent(t, before, dumpAll(t, db))
	if got := schemaVersion(t, db); got != membersVersion-1 {
		t.Errorf("版本 %d", got)
	}
}

// 退回上一版：已有的人原样；还没注册的回到预先批准的名单；没有账号名的本地账号拿到一个
func TestMigrateMembers_Down(t *testing.T) {
	t.Parallel()
	db := openTestDBAt(t, membersVersion-1)
	mustExec(t, db, `INSERT INTO users (id, kind, username, password_hash, email, role, status, created_at, updated_at) VALUES (1, 'local', 'alice', '', 'alice@example.com', 3, 1, '2026-12-01T00:00:00Z', '')`,
		`INSERT INTO users (id, kind, password_hash, email, role, status, created_at, updated_at) VALUES (2, 'social', '', 'Bob@example.com', 1, 0, '2026-12-01T00:00:00Z', '')`)
	const people = `SELECT id, kind, username, email, role, status FROM users ORDER BY id`
	before := dump(t, db, people)
	migrateTo(t, db, membersVersion)
	mustExec(t, db,
		`INSERT INTO users (kind, password_hash, email, role, added_by_id, added_by, created_at, updated_at) VALUES ('local', '', 'carol@example.com', 2, 1, 'alice', '2026-12-29T00:00:00Z', '')`,
		`INSERT INTO users (id, kind, password_hash, email, role, registered_at, created_at, updated_at) VALUES (9, 'local', '', 'dora@example.com', 1, '2026-12-29T00:00:00Z', '2026-12-29T00:00:00Z', '')`)
	migrateDownTo(t, db, membersVersion-1)
	if got := dump(t, db, `SELECT email, role, added_by_id, added_by, created_at FROM preapproved_emails`); got != "[{carol@example.com true} {2 true} {1 true} {alice true} {2026-12-29T00:00:00Z true}]\n" {
		t.Errorf("预先批准的 %s", got)
	}
	if got := scalar(t, db, `SELECT username FROM users WHERE id = 9`); got != "user-9" {
		t.Errorf("没有账号名的退回后 %q", got)
	}
	mustExec(t, db, `DELETE FROM users WHERE id = 9`)
	if after := dump(t, db, people); after != before {
		t.Errorf("之前：\n%s之后：\n%s", before, after)
	}
}
