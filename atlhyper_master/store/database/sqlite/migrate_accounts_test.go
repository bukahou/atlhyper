package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"

	"github.com/pressly/goose/v3"
	sqlitedriver "modernc.org/sqlite"

	"AtlHyper/atlhyper_master/store/database/sqlite/schema"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqliteconn"
)

// accountsVersion 账号分成三种的那一版（重建 users）
const accountsVersion = 109

// openLikeMaster 用主控的连接参数（检查外键）打开一份第 version 版的库
func openLikeMaster(t *testing.T, version int64) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "master.db")
	writeSchemaImage(t, path, version)
	return reopenLikeMaster(t, path), path
}

func reopenLikeMaster(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sqliteconn.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustExec(t *testing.T, db *sql.DB, statements ...string) {
	t.Helper()
	for _, s := range statements {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// seedOldAccounts 旧库里的几种账号与挂在它们下面的：本地 alice、经外部身份的 bob 与 dana、服务账号 ci-bot；
// 编号最大的 eve 已经删掉（编号 9 不能再发给别人）
func seedOldAccounts(t *testing.T, db *sql.DB) {
	t.Helper()
	user := func(id int, name, hash, display, kind string) string {
		return fmt.Sprintf(`INSERT INTO users (id, username, password_hash, display_name, email, role, status, kind, created_at, updated_at, last_login_at, last_login_ip)
			VALUES (%d, '%s', '%s', '%s', '%s@example.com', %d, %d, '%s', '2026-12-01T00:00:00Z', '2026-12-02T00:00:00Z', '2026-12-03T00:00:00Z', '203.0.113.7')`,
			id, name, hash, display, name, id%4, id%2, kind)
	}
	session := func(id string, user int, method string) string {
		return fmt.Sprintf(`INSERT INTO auth_sessions (id, user_id, method, created_at, last_used_at, idle_expires_at, expires_at)
			VALUES ('%s', %d, '%s', '2026-12-01T00:00:00Z', '2026-12-01T01:00:00Z', '2026-12-08T00:00:00Z', '2026-12-31T00:00:00Z')`, id, user, method)
	}
	mustExec(t, db,
		user(1, "alice", "hash-a", "Alice", "human"), user(2, "bob", "", "Bob", "human"),
		user(3, "ci-bot", "!", "CI", "service"), user(5, "dana", "", "", "human"), user(9, "eve", "hash-e", "Eve", "human"),
		`DELETE FROM users WHERE id = 9`,
		`INSERT INTO user_identities (user_id, issuer, subject, created_at) VALUES (2, 'https://id.example.com/', 'sub-bob', '2026-12-01T00:00:00Z')`,
		`INSERT INTO user_identities (user_id, issuer, subject, created_at) VALUES (5, 'https://login.example.org/tenant/v2.0', 'sub-dana', '2026-12-01T00:00:00Z')`,
		session("s-alice", 1, "password"), session("s-bob", 2, "oidc"),
		`INSERT INTO auth_refresh_tokens (token_hash, session_id, issued_at) VALUES ('t-alice-1', 's-alice', '2026-12-01T00:00:00Z')`,
		`INSERT INTO auth_refresh_tokens (token_hash, session_id, parent_hash, issued_at, used_at) VALUES ('t-alice-2', 's-alice', 't-alice-1', '2026-12-01T01:00:00Z', '2026-12-01T02:00:00Z')`,
		`INSERT INTO auth_refresh_tokens (token_hash, session_id, issued_at) VALUES ('t-bob', 's-bob', '2026-12-01T00:00:00Z')`,
		`INSERT INTO api_tokens (user_id, name, token_hash, token_prefix, created_by, created_at) VALUES (3, 'ci', 'hash-ci', 'atlp_ci', 'alice', '2026-12-01T00:00:00Z')`,
	)
}

// oldColumns 升级前就有的列，按编号排好的全部内容：升级前后逐字节比
var oldColumns = map[string]string{
	"users":               `SELECT id, username, password_hash, display_name, email, role, status, created_at, updated_at, last_login_at, last_login_ip FROM users ORDER BY id`,
	"user_identities":     `SELECT id, user_id, issuer, subject, created_at FROM user_identities ORDER BY id`,
	"auth_sessions":       `SELECT id, user_id, method, created_at, last_used_at, idle_expires_at, expires_at, revoked_at, revoke_reason FROM auth_sessions ORDER BY id`,
	"auth_refresh_tokens": `SELECT token_hash, session_id, parent_hash, issued_at, used_at FROM auth_refresh_tokens ORDER BY token_hash`,
	"api_tokens":          `SELECT id, user_id, name, token_hash, token_prefix, expires_at, last_used_at, created_by, created_at, revoked_at FROM api_tokens ORDER BY id`,
}

func dump(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out strings.Builder
	for rows.Next() {
		values, dest := make([]sql.NullString, len(cols)), make([]any, len(cols))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(&out, values)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func dumpAll(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	out := map[string]string{}
	moved := scalar(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'idp_local_passwords'`) == "1"
	for table, query := range oldColumns {
		if table == "users" && moved { // 第 110 版起本地账号的口令在身份内核的表里：从那里读，比的仍是同一份内容
			query = strings.Replace(query, "password_hash", `CASE kind WHEN 'local' THEN password_hash || COALESCE((SELECT p.password_hash FROM idp_local_passwords p WHERE p.user_id = CAST(users.id AS TEXT)), '') ELSE password_hash END`, 1)
		}
		if out[table] = dump(t, db, query); out[table] == "" {
			t.Fatalf("%s 是空的，比不出丢没丢", table)
		}
	}
	return out
}

func wantSameContent(t *testing.T, before, after map[string]string) {
	t.Helper()
	for table := range before {
		if before[table] != after[table] {
			t.Errorf("%s 升级之后变了\n之前：\n%s之后：\n%s", table, before[table], after[table])
		}
	}
}

// 带着会话、刷新令牌、服务账号令牌、外部身份的旧库升上来（连接参数与主控相同，检查着外键）：一行不少、内容不变，
// 种类按有没有外部身份分好。第 101 版是 v3 的库
func TestMigrateAccounts_KeepsEverything(t *testing.T) {
	for _, from := range []int64{101, accountsVersion - 1} {
		t.Run(fmt.Sprintf("from_v%d", from), func(t *testing.T) {
			t.Parallel()
			db, _ := openLikeMaster(t, from)
			seedOldAccounts(t, db)
			before := dumpAll(t, db)
			if err := migrate(db); err != nil {
				t.Fatalf("升级: %v", err)
			}
			wantSameContent(t, before, dumpAll(t, db))

			if got, want := dump(t, db, `SELECT username, kind, upstream, internal_id FROM users ORDER BY id`),
				"[{alice true} {local true} { false} { false}]\n"+
					"[{bob true} {social true} {id.example.com true} { false}]\n"+
					"[{ci-bot true} {service true} { false} { false}]\n"+
					"[{dana true} {social true} {login.example.org true} { false}]\n"; got != want {
				t.Errorf("种类与上游\n得到 %s期望 %s", got, want)
			}
			if got := dump(t, db, `SELECT DISTINCT authenticated_at, upstream FROM auth_sessions`); got != "[{ false} { false}]\n" {
				t.Errorf("升级前的登录不知道什么时候认证的、经哪个上游，得到 %s", got)
			}

			// 删过的最大编号不再发出去
			mustExec(t, db, `INSERT INTO users (kind, username, password_hash, created_at, updated_at) VALUES ('local', 'frank', 'x', '', '')`)
			if id := scalar(t, db, `SELECT id FROM users WHERE username = 'frank'`); id != "10" {
				t.Errorf("新建的人拿到编号 %s，期望 10（9 是删掉的人的）", id)
			}
			// 级联照旧：升级之后主控的连接仍在检查外键
			mustExec(t, db, `DELETE FROM users WHERE id = 1`)
			if n := scalar(t, db, `SELECT (SELECT COUNT(*) FROM auth_sessions WHERE user_id = 1) + (SELECT COUNT(*) FROM auth_refresh_tokens WHERE session_id = 's-alice')`); n != "0" {
				t.Errorf("删掉账号之后还留着它的 %s 行登录", n)
			}
			if got := schemaVersion(t, db); got != latestVersion(t) {
				t.Errorf("版本 %d", got)
			}
		})
	}
}

// 一个用户都没有的库（从没建过号）也升得上来，之后编号从 1 开始
func TestMigrateAccounts_NoUsers(t *testing.T) {
	t.Parallel()
	db, _ := openLikeMaster(t, accountsVersion-1)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO users (kind, username, password_hash, created_at, updated_at) VALUES ('local', 'alice', 'x', '', '')`)
	if id := scalar(t, db, `SELECT id FROM users`); id != "1" {
		t.Errorf("编号 %s", id)
	}
}

// 新的约束：种类漏写建不出来；第三方账号可以没有用户名（多个也不相撞），别的种类必须有；用户名三种合在一起唯一；稳定键唯一
func TestMigrateAccounts_Constraints(t *testing.T) {
	t.Parallel()
	db := openLatestTestDB(t)
	insert := func(columns, values string) error {
		_, err := db.Exec(`INSERT INTO users (password_hash, created_at, updated_at, ` + columns + `) VALUES ('', '', '', ` + values + `)`)
		return err
	}
	for _, ok := range [][2]string{
		{"kind, username", "'local', 'alice'"}, {"kind, username", "'service', 'bot'"}, {"kind", "'social'"}, {"kind", "'social'"},
		{"kind, username, internal_id", "'social', 'old-name', 'k1'"},
	} {
		if err := insert(ok[0], ok[1]); err != nil {
			t.Errorf("(%s) = (%s)：%v", ok[0], ok[1], err)
		}
	}
	for _, bad := range [][2]string{
		{"username", "'nokind'"}, {"kind, username", "'human', 'x'"}, {"kind", "'local'"}, {"kind", "'service'"},
		{"kind, username", "'local', 'old-name'"}, {"kind, username", "'social', 'alice'"},
		{"kind, internal_id", "'social', 'k1'"}, {"kind, username, internal_id", "'local', 'y', 'k2'"},
	} {
		if err := insert(bad[0], bad[1]); err == nil {
			t.Errorf("(%s) = (%s) 应建不出来", bad[0], bad[1])
		}
	}
}

// 在检查着外键的连接上直接跑这一份：开头就停下，什么都没动（不然子表会被级联清空）
func TestMigrateAccounts_RefusesWhileCheckingForeignKeys(t *testing.T) {
	t.Parallel()
	db, _ := openLikeMaster(t, accountsVersion-1)
	seedOldAccounts(t, db)
	before := dumpAll(t, db)
	provider, err := newMigrationProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(context.Background(), accountsVersion); err == nil {
		t.Error("检查着外键时应失败")
	}
	wantSameContent(t, before, dumpAll(t, db))
	if got := schemaVersion(t, db); got != accountsVersion-1 {
		t.Errorf("版本 %d", got)
	}
}

// editedSchema 这一份迁移改过一处的整套迁移
func editedSchema(t *testing.T, old, new string) fs.FS {
	t.Helper()
	files := fstest.MapFS{}
	entries, err := fs.ReadDir(schema.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	edited := false
	for _, e := range entries {
		content, err := fs.ReadFile(schema.FS, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(e.Name(), fmt.Sprintf("%05d_", accountsVersion)) && bytes.Contains(content, []byte(old)) {
			content, edited = bytes.Replace(content, []byte(old), []byte(new), 1), true
		}
		files[e.Name()] = &fstest.MapFile{Data: content}
	}
	if !edited {
		t.Fatalf("迁移里没有 %q", old)
	}
	return files
}

// upWith 用 files 在不检查外键的连接上升到这一版
func upWith(t *testing.T, path string, files fs.FS) error {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(0)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, files, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.UpTo(context.Background(), accountsVersion)
	return err
}

// 重建之后多出了指向不存在的用户的行、或子表少了行：整份退回，库还是原来的样子，照常能再升
func TestMigrateAccounts_RolledBackWhenRowsGoMissing(t *testing.T) {
	for label, edit := range map[string][2]string{
		"灌新表时漏了一个有登录的人": {") i ON i.user_id = u.id;", ") i ON i.user_id = u.id WHERE u.id <> 1; UPDATE accounts_rebuild SET before = before - 1 WHERE what = 'users';"},
		"漏了一个没有登录的人":    {") i ON i.user_id = u.id;", ") i ON i.user_id = u.id WHERE u.id <> 5;"},
		"子表少了一行":        {"DROP TABLE users;", "DROP TABLE users; DELETE FROM auth_sessions WHERE id = 's-bob';"},
	} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			db, path := openLikeMaster(t, accountsVersion-1)
			seedOldAccounts(t, db)
			before := dumpAll(t, db)
			if err := upWith(t, path, editedSchema(t, edit[0], strings.ReplaceAll(edit[1], "; ", ";\n"))); err == nil {
				t.Error("应失败")
			}
			wantSameContent(t, before, dumpAll(t, db))
			if err := migrate(db); err != nil {
				t.Fatalf("之后照常升级: %v", err)
			}
			wantSameContent(t, before, dumpAll(t, db))
		})
	}
}

// 手工改过的库里原来就有指向不存在的用户的登录：不挡升级，那一行也照旧留着
func TestMigrateAccounts_OldOrphansDoNotBlock(t *testing.T) {
	t.Parallel()
	db, path := openLikeMaster(t, accountsVersion-1)
	seedOldAccounts(t, db)
	loose := openTestDBFile(t, path) // 不检查外键
	mustExec(t, loose, `INSERT INTO auth_sessions (id, user_id, method, created_at, last_used_at, idle_expires_at, expires_at) VALUES ('s-gone', 404, 'password', '', '', '', '')`)
	before := dumpAll(t, db)
	if err := migrate(db); err != nil {
		t.Fatalf("升级: %v", err)
	}
	wantSameContent(t, before, dumpAll(t, db))
}

// killedAt 迁移做到这几处时进程被强行杀掉
var killedAt = map[string][2]string{
	"旧表删掉之后、改名之前": {"ALTER TABLE users_rebuilt RENAME TO users;", "SELECT kill_this_process();\nALTER TABLE users_rebuilt RENAME TO users;"},
	"全部做完、提交之前":   {"DROP TABLE accounts_rebuild;", "DROP TABLE accounts_rebuild;\nSELECT kill_this_process();"},
}

const (
	killDatabaseEnv = "ATLHYPER_TEST_KILL_DATABASE"
	killAtEnv       = "ATLHYPER_TEST_KILL_AT"
)

// 做到一半进程被强行杀掉：库停在旧的样子，下次启动照常升上来，一行不少
func TestMigrateAccounts_KilledHalfway(t *testing.T) {
	if path := os.Getenv(killDatabaseEnv); path != "" { // 被杀的那个进程
		sqlitedriver.MustRegisterScalarFunction("kill_this_process", 0, func(*sqlitedriver.FunctionContext, []driver.Value) (driver.Value, error) {
			return nil, errors.Join(syscall.Kill(os.Getpid(), syscall.SIGKILL), errors.New("没杀掉"))
		})
		edit := killedAt[os.Getenv(killAtEnv)]
		t.Fatalf("应在这之前被杀掉: %v", upWith(t, path, editedSchema(t, edit[0], edit[1])))
	}
	for label := range killedAt {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			db, path := openLikeMaster(t, accountsVersion-1)
			seedOldAccounts(t, db)
			before := dumpAll(t, db)
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}

			child := exec.Command(os.Args[0], "-test.run", "^TestMigrateAccounts_KilledHalfway$")
			child.Env = append(os.Environ(), killDatabaseEnv+"="+path, killAtEnv+"="+label)
			output, err := child.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatalf("那个进程应被 SIGKILL 结束: %v\n%s", err, output)
			}

			db = reopenLikeMaster(t, path)
			if got := schemaVersion(t, db); got != accountsVersion-1 {
				t.Errorf("被杀之后版本 %d", got)
			}
			wantSameContent(t, before, dumpAll(t, db))
			if err := migrate(db); err != nil {
				t.Fatalf("接着升级: %v", err)
			}
			wantSameContent(t, before, dumpAll(t, db))
			if got := schemaVersion(t, db); got != latestVersion(t) {
				t.Errorf("接着升级之后版本 %d", got)
			}
		})
	}
}

// 退回上一版：三种账号并回两种，会话与令牌一行不少；没有用户名的第三方账号拿到一个
func TestMigrateAccounts_Down(t *testing.T) {
	t.Parallel()
	db := openTestDBAt(t, accountsVersion-1)
	seedOldAccounts(t, db)
	before := dumpAll(t, db)
	migrateTo(t, db, accountsVersion)
	mustExec(t, db, `INSERT INTO users (kind, password_hash, created_at, updated_at) VALUES ('social', '', '', '')`)
	migrateDownTo(t, db, accountsVersion-1)
	if got := scalar(t, db, `SELECT username || '|' || kind FROM users WHERE id = 10`); got != "user-10|human" {
		t.Errorf("没有用户名的第三方账号退回后 %q", got)
	}
	mustExec(t, db, `DELETE FROM users WHERE id = 10`)
	wantSameContent(t, before, dumpAll(t, db))
}
