package externallogin

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/account/accounttest"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/auth/membership"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
)

func openTestDB(t *testing.T) *database.DB {
	t.Helper()
	db := sqlitetest.Open(t) // 真的 SQLite 文件、主控的连接参数、全部迁移
	repo.Init(db, sqlite.NewDialect())
	return db
}

// listedFirst 给契约测试用：它建的每个号都先有名单里的一行。契约里有没有邮箱的、几个号邮箱一样的，所以那一行的邮箱另起，
// 不用交来的那个（真的登录时用的就是交来的）
type listedFirst struct {
	*membership.Membership
	db   *database.DB
	next *atomic.Int64
}

func (l listedFirst) RegisterExternal(ctx context.Context, on database.Queryer, _ string, user *database.SocialUser, identity *database.SocialIdentity) error {
	email := fmt.Sprintf("listed-%d@example.com", l.next.Add(1))
	if _, err := l.db.Members.Add(ctx, on, database.NewMember{Email: email, Role: 1}); err != nil {
		return err
	}
	return l.Membership.RegisterExternal(ctx, on, email, user, identity)
}

func newStore(db *database.DB) *socialAccounts {
	return &socialAccounts{repo: db.SocialAccount, members: membership.NewMembership(db.Members), upstream: "example"}
}

// 内核对账号存储的全部约定（建号、并发首次登录、逐字节比较、撞稳定键、改资料……）
func TestSocialAccounts_KernelContract(t *testing.T) {
	accounttest.Run(t, func(t *testing.T) accounttest.Env {
		db := openTestDB(t)
		store := newStore(db)
		store.members = listedFirst{membership.NewMembership(db.Members), db, &atomic.Int64{}}
		return accounttest.Env{Store: store, Tag: "t", NoUsernames: true}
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
	store := newStore(db)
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
// 邮箱和名单对不上的照样算能用：算进去的话资料不再刷新，把新邮箱加进名单也回不来
func TestSocialAccounts_OnlyDisabledIsNotEnabled(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	store := newStore(db)
	id := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "alice"})
	if err := store.UpdateProfile(ctx, kernelID(id), account.Profile{Name: "Alice", Email: "Alice@New.example", EmailVerified: true}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetUserByID(ctx, kernelID(id)); err != nil || !got.Usable() || got.Email != "Alice@New.example" {
		t.Errorf("上游换了邮箱：%+v %v", got, err)
	}
	if u, _ := db.User.GetByID(ctx, id); u.Email != "alice@example.com" {
		t.Errorf("刷新资料⛔ 不能动名单上的邮箱：%q", u.Email)
	}
	if err := db.User.ChangeStatus(ctx, id, database.UserStatusDisabled); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetUserByID(ctx, kernelID(id)); err != nil || got == nil || got.Usable() {
		t.Errorf("停用的：%+v %v", got, err)
	}
}
