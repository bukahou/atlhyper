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
	local := &database.User{Username: "alice", PasswordHash: "x", Status: 1}
	bot := &database.User{Username: "ci-bot", Status: 1}
	if err := db.User.Create(ctx, local); err != nil {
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
