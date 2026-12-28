package sqlite

import (
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

// applicantsVersion 第一次用外部账号登录要批准的那一版
const applicantsVersion = 112

// 上一版的库升上来：已有的人一个不少、一列不变（外部账号都算批准过），登录、令牌都在；退回去只清掉还没批准的
func TestMigrateApplicants_ExistingPeopleUntouched(t *testing.T) {
	db, _ := openLikeMaster(t, accountsVersion-1)
	seedOldAccounts(t, db)
	if err := withForeignKeysOff(t.Context(), db, func(p *goose.Provider) error {
		_, err := p.UpTo(t.Context(), accountsVersion)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	provider, err := newMigrationProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), applicantsVersion-1); err != nil {
		t.Fatal(err)
	}
	before, status := dumpAll(t, db), dump(t, db, `SELECT id, kind, status, role FROM users ORDER BY id`)
	if _, err := provider.UpTo(t.Context(), applicantsVersion); err != nil {
		t.Fatal(err)
	}
	wantSameContent(t, before, dumpAll(t, db))
	if after := dump(t, db, `SELECT id, kind, status, role FROM users ORDER BY id`); after != status || !strings.Contains(status, "social") {
		t.Errorf("状态与等级变了\n之前：\n%s之后：\n%s", status, after)
	}
	if n := scalar(t, db, `SELECT COUNT(*) FROM users WHERE last_attempt_at IS NOT NULL OR status NOT IN (0, 1)`); n != "0" {
		t.Errorf("%s 个已有的人变成了没批准的", n)
	}

	mustExec(t, db, `INSERT INTO users (id, kind, password_hash, status, created_at, updated_at) VALUES (20, 'social', '', 2, '2026-12-28T00:00:00Z', '2026-12-28T00:00:00Z')`,
		`INSERT INTO user_identities (user_id, issuer, subject, created_at) VALUES (20, 'https://id.example.com/', 'sub-new', '2026-12-28T00:00:00Z')`,
		`INSERT INTO preapproved_emails (email, role, added_by_id, added_by, created_at) VALUES ('carol@example.com', 1, 1, 'alice', '2026-12-28T00:00:00Z')`)
	if _, err := provider.DownTo(t.Context(), applicantsVersion-1); err != nil {
		t.Fatal(err)
	}
	wantSameContent(t, before, dumpAll(t, db))
}
