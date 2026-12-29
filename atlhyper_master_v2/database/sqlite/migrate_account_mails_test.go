package sqlite

import "testing"

// 第 115 版：以前建的本地账号，名单上的邮箱从此能拿来登录；外部账号与服务账号的、没有邮箱的不动
func TestMigrateAccountMails_ListedEmailsSignIn(t *testing.T) {
	t.Parallel()
	db := openTestDBAt(t, 114)
	mustExec(t, db,
		`INSERT INTO users (id, kind, username, password_hash, email, created_at, updated_at) VALUES (1, 'local', 'alice', '', 'alice@example.com', '', '')`,
		`INSERT INTO users (id, kind, username, password_hash, created_at, updated_at) VALUES (2, 'local', 'ops', '', '', '')`,
		`INSERT INTO users (id, kind, password_hash, email, created_at, updated_at) VALUES (3, 'social', '', 'bob@example.com', '', '')`,
		`INSERT INTO users (id, kind, username, password_hash, email, created_at, updated_at) VALUES (4, 'service', 'bot', '', 'bot@example.com', '', '')`)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, db, `SELECT group_concat(id || ':' || email_verified, ' ') FROM (SELECT * FROM users ORDER BY id)`); got != "1:1 2:0 3:0 4:0" {
		t.Errorf("%s", got)
	}
}
