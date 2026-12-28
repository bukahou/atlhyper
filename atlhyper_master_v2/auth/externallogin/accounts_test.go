package externallogin

import (
	"context"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/account/accounttest"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
)

func openTestDB(t *testing.T) *database.DB {
	t.Helper()
	db := sqlitetest.Open(t) // 真的 SQLite 文件、主控的连接参数、全部迁移
	repo.Init(db, sqlite.NewDialect())
	return db
}

// 内核对账号存储的全部约定（建号、并发首次登录、逐字节比较、撞稳定键、改资料……）
func TestSocialAccounts_KernelContract(t *testing.T) {
	accounttest.Run(t, func(t *testing.T) accounttest.Env {
		return accounttest.Env{Store: &socialAccounts{repo: openTestDB(t).SocialAccount, upstream: "example"}, Tag: "t", NoUsernames: true}
	})
}

// 本地账号与服务账号的编号对它不存在；不像我们发出去的编号当没有这个人，不报错
func TestSocialAccounts_OtherKindsDoNotExist(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	local := &database.User{Username: "alice", Status: 1}
	bot := &database.User{Username: "ci-bot", Status: 1}
	if err := db.LocalAccount.Create(ctx, local); err != nil {
		t.Fatal(err)
	}
	if err := db.ServiceAccount.Create(ctx, bot); err != nil {
		t.Fatal(err)
	}
	store := &socialAccounts{repo: db.SocialAccount, upstream: "example"}
	for _, id := range []account.UserID{kernelID(local.ID), kernelID(bot.ID), "", "0", "-1", " 1", "01", "+1", "1.0", "99999999999999999999"} {
		if u, err := store.GetUserByID(ctx, id); u != nil || err != nil {
			t.Errorf("编号 %q：%+v %v", id, u, err)
		}
	}
	for _, name := range []string{"alice", "ci-bot"} {
		if taken, err := store.ExistsUsername(ctx, name); err != nil || !taken {
			t.Errorf("用户名 %s 被别的种类占着，查重要算上：%v %v", name, taken, err)
		}
	}
}

// 停用的账号交给内核时就是「不能用」：在建会话之前就登不进，资料也不再刷新。
// 等批准、没有通过的要走到我们自己的那一步才说得出准确的话，交给内核时算能用；认不得的状态不算
func TestSocialAccounts_DisabledIsNotEnabled(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	store := &socialAccounts{repo: db.SocialAccount, upstream: "example"}
	u := &account.User{InternalID: "k", Name: "Alice", Enabled: true}
	if err := store.CreateUserWithIdentity(ctx, u, &account.FederatedIdentity{Provider: "https://id.example.com", Subject: "s"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.User.GetByID(ctx, accountID(u.ID)); got == nil || got.Status != database.UserStatusWaiting || got.Role != 0 {
		t.Errorf("第一次来的人是等批准、0 级：%+v", got)
	}
	for status, want := range map[int]bool{database.UserStatusActive: true, database.UserStatusDisabled: false, database.UserStatusWaiting: true, database.UserStatusRejected: true, 4: false} {
		if _, err := db.Conn.Exec(`UPDATE users SET status = ? WHERE id = ?`, status, accountID(u.ID)); err != nil {
			t.Fatal(err)
		}
		if got, err := store.GetUserByID(ctx, u.ID); err != nil || got == nil || got.Usable() != want {
			t.Errorf("状态 %d：%+v %v，能用应为 %v", status, got, err, want)
		}
	}
}
