package sqlite

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore"

	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// kernelVersion 建身份内核的表、把口令搬过去的那一版
const kernelVersion = 110

// 迁移里抄的建表语句与内核给的逐字相同。内核加了新的一步时这里会红：另写一份迁移，⛔ 不改已经发布的
func TestKernelSchema_SameAsTheKernel(t *testing.T) {
	raw, err := fs.ReadFile(schema.FS, "00110_local_account_kernel.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, begun := strings.Cut(string(raw), "-- kernel:begin\n")
	ours, _, ended := strings.Cut(rest, "-- kernel:end\n")
	if !begun || !ended {
		t.Fatal("找不到抄来的那一段")
	}
	steps := sqlstore.SQLite.Migrations()
	if len(steps) != 1 {
		t.Fatalf("内核有 %d 步建表，这里只抄了第 1 步", len(steps))
	}
	if want := strings.Join(steps[0].Statements, ";\n") + ";\n"; ours != want {
		t.Errorf("与内核给的不同：\n%s\n应为：\n%s", ours, want)
	}
}

// 内核核对得过：表建好了、版本对；还没升到这一版的库核对不过
func TestKernelSchema_PassesTheKernelsCheck(t *testing.T) {
	db, _ := openLikeMaster(t, kernelVersion-1)
	ctx := context.Background()
	if err := sqlstore.CheckSchema(ctx, db, sqlstore.SQLite); err == nil {
		t.Error("还没建表时应当核对不过")
	}
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := sqlstore.CheckSchema(ctx, db, sqlstore.SQLite); err != nil {
		t.Error(err)
	}
}

// 口令搬到身份内核的表里：本地账号的一字不差、原来那一列清空；没有口令的不搬；第三方账号没有口令可搬；服务账号的占位照旧
func TestMigrateLocalPasswords(t *testing.T) {
	db, _ := openLikeMaster(t, kernelVersion-1)
	user := func(id, kind, name, hash string) string {
		return `INSERT INTO users (id, kind, username, password_hash, status, created_at, updated_at) VALUES (` + id + `, '` + kind + `', ` + name + `, '` + hash + `', 1, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`
	}
	const bcryptHash = "$2a$10$abcdefghijklmnopqrstuuPLACEHOLDERplaceholderPLACEHOLDER"
	mustExec(t, db, user("1", "local", "'alice'", bcryptHash), user("2", "local", "'bob'", ""), user("3", "social", "NULL", ""),
		user("4", "service", "'ci-bot'", "!service-account-has-no-password"), user("5", "local", "'odd'", strings.Repeat("x", 300)),
		user("12", "local", "'Ops-Admin'", "hash-ops"))
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		`SELECT group_concat(user_id || '=' || password_hash, ' ') FROM (SELECT * FROM idp_local_passwords ORDER BY CAST(user_id AS INTEGER))`: "1=" + bcryptHash + " 12=hash-ops",
		`SELECT COUNT(*) FROM idp_local_passwords WHERE must_change <> 0 OR changed_at IS NOT NULL`:                                            "0",
		`SELECT group_concat(id || '=' || password_hash, ' ') FROM (SELECT * FROM users ORDER BY id)`:                                          "1= 2= 3= 4=!service-account-has-no-password 5= 12=",
		`SELECT COUNT(*) FROM users WHERE email_verified <> 0`:                                                                                 "0",
	} {
		if got := scalar(t, db, query); got != want {
			t.Errorf("%s\n得到 %q\n应为 %q", query, got, want)
		}
	}
	// 只有证明过的邮箱要唯一：没证明过的可以相同（以前就能重复填）
	mustExec(t, db, `UPDATE users SET email = 'team@example.com' WHERE kind = 'local'`, `UPDATE users SET email_verified = 1 WHERE id = 1`)
	if _, err := db.Exec(`UPDATE users SET email_verified = 1 WHERE id = 2`); err == nil {
		t.Error("两个本地账号不能都证明过同一个邮箱")
	}
}
