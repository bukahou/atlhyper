package repo_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

// 名单里等级更低的一行并进管理员的账号时，只剩他一个进得来的管理员就不往下改：两个管理员同时并、并的同时降另一个，都恰好留一个
func TestConcurrent_AbsorbKeepsAnAdmin(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	first, second := createSocial(t, db, "Alice", "sub-1").ID, createSocial(t, db, "Bob", "sub-2").ID
	admins := func() {
		t.Helper()
		for _, id := range []int64{first, second} {
			if err := db.User.ChangeRole(ctx, id, database.UserRoleAdmin); err != nil {
				t.Fatal(err)
			}
		}
	}
	// 上游的邮箱换成了 email，名单里有这一行，0 级、还没注册
	moved := func(id int64, email string) func() error {
		t.Helper()
		if err := db.SocialAccount.UpdateProfile(ctx, id, database.SocialProfile{Email: email}); err != nil {
			t.Fatal(err)
		}
		if listed, err := db.Members.Add(ctx, db.Conn, database.NewMember{Email: email}); err != nil || listed == 0 {
			t.Fatalf("加进名单 %s：%d（%v）", email, listed, err)
		}
		return func() error {
			return db.Members.InTx(ctx, func(on database.Queryer) error {
				absorbed, err := db.Members.Absorb(ctx, on, id, email)
				if err == nil && absorbed == nil {
					err = errors.New("没有并进来")
				}
				return err
			})
		}
	}
	oneLeft := func(round int, what string) {
		t.Helper()
		if left, err := db.User.UsableAdmins(ctx); err != nil || len(left) != 1 {
			t.Errorf("第 %d 轮，%s：进得来的管理员是 %v，应恰好一个（%v）", round, what, left, err)
		}
	}
	for round := range concurrentRounds {
		admins()
		both := together(moved(first, fmt.Sprintf("alice-%d@example.com", round)), moved(second, fmt.Sprintf("bob-%d@example.com", round)))
		if err := errors.Join(both...); err != nil {
			t.Errorf("第 %d 轮：%v", round, err)
		}
		oneLeft(round, "两个同时并")

		admins()
		results := together(moved(first, fmt.Sprintf("alice-%d-again@example.com", round)), func() error { return db.User.ChangeRole(ctx, second, 0) })
		if results[0] != nil || !errors.Is(results[1], database.ErrLastActiveAdmin) {
			t.Errorf("第 %d 轮：并进来 %v；降另一个 %v，应是「%v」", round, results[0], results[1], database.ErrLastActiveAdmin)
		}
		oneLeft(round, "并的同时降另一个")
	}
}
