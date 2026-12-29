package sqlite

import "testing"

// 第 115 版：以前建的账号，邮箱证明过没有照旧 —— 没证明过的等本人确认
func TestMigrateAccountMails_KeepsWhatWasProven(t *testing.T) {
	t.Parallel()
	db := openTestDBAt(t, 114)
	mustExec(t, db,
		`INSERT INTO users (id, kind, username, password_hash, email, created_at, updated_at) VALUES (1, 'local', 'alice', '', 'alice@example.com', '', '')`,
		`INSERT INTO users (id, kind, username, password_hash, email, email_verified, created_at, updated_at) VALUES (2, 'local', 'ops', '', 'ops@example.com', 1, '', '')`,
		`INSERT INTO users (id, kind, password_hash, email, created_at, updated_at) VALUES (3, 'social', '', 'bob@example.com', '', '')`,
		`INSERT INTO users (id, kind, username, password_hash, email, created_at, updated_at) VALUES (4, 'service', 'bot', '', 'bot@example.com', '', '')`)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, db, `SELECT group_concat(id || ':' || email_verified, ' ') FROM (SELECT * FROM users ORDER BY id)`); got != "1:0 2:1 3:0 4:0" {
		t.Errorf("%s", got)
	}
}
