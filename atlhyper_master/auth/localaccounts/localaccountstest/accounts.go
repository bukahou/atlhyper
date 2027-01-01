// Package localaccountstest 测试里装配好的本地账号：真的 SQLite、真的内核，密钥是占位的
package localaccountstest

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/auth/localaccounts"
	"AtlHyper/atlhyper_master/auth/membership"
	"AtlHyper/atlhyper_master/store/database"
)

// RootKey 占位的根密钥
const RootKey = "local-accounts-test-root-key-placeholder"

// New 与主控同样的装配；change 改配置
func New(t testing.TB, db *database.DB, sessions localaccounts.Sessions, change ...func(*localaccounts.Config)) *localaccounts.LocalAccounts {
	t.Helper()
	cfg := localaccounts.Config{DB: db.Conn, Dialect: db.Engine.KernelDialects().LocalAccounts, Users: db.LocalAccount, Sessions: sessions, Roster: membership.NewMembership(db.Members), RootKey: RootKey, SourceKnown: true}
	for _, c := range change {
		c(&cfg)
	}
	accounts, err := localaccounts.NewLocalAccounts(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return accounts
}

// Named 一个有账号名、当时就算注册过的本地账号（成员名单之前建的那种），还没有口令；返回编号
func Named(t testing.TB, db *database.DB, username string, role int) int64 {
	t.Helper()
	u := &database.User{Username: username, Role: role, Status: database.UserStatusActive}
	if err := db.LocalAccount.Create(context.Background(), u); err != nil {
		t.Fatalf("建号 %s：%v", username, err)
	}
	return u.ID
}

// Member 同 Named，口令也设好（走真的路：发设定码、凭码设口令）
func Member(t testing.TB, db *database.DB, accounts *localaccounts.LocalAccounts, username, password string, role int) int64 {
	t.Helper()
	id := Named(t, db, username, role)
	SetPassword(t, accounts, id, password)
	return id
}

// MarkPasswordSet 让这个账号算设过口令，不真的算一次哈希（登不进去）；只看「设没设过」的测试用
func MarkPasswordSet(t testing.TB, db *database.DB, userID int64) {
	t.Helper()
	if _, err := db.Conn.Exec(`INSERT INTO idp_local_passwords (user_id, password_hash) VALUES (CAST(? AS TEXT), 'placeholder')`, userID); err != nil {
		t.Fatal(err)
	}
}

// SetPassword 凭一个新发的设定码把口令设成 password
func SetPassword(t testing.TB, accounts *localaccounts.LocalAccounts, userID int64, password string) {
	t.Helper()
	ctx := context.Background()
	code, err := accounts.IssueSetupCode(ctx, 0, userID, false)
	if err != nil {
		t.Fatalf("发设定码：%v", err)
	}
	if set, err := accounts.AcceptSetupCode(ctx, code.Username, code.Code, password, localaccounts.Client{}); err != nil || set.SignedIn == nil {
		t.Fatalf("凭设定码设口令：%+v %v", set, err)
	}
}
