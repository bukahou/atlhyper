package operations

import (
	"context"
	"errors"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts/localaccountstest"
)

// 「至少留一个管理员」只数进得来的：还没用设定码设密码的本地管理员不算 —— 只剩他的话，码丢了就没有人进得来。
// 用外部账号登录的算。进不来的那个自己可以动
func TestMembers_OnlyAdminsWhoCanSignInCount(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	usable := func(want ...int64) {
		t.Helper()
		got, err := m.db.User.UsableAdmins(ctx)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("进得来的管理员 %v %v，应为 %v", got, err, want)
		}
	}
	ops, boss := m.ops.UserID, m.local("boss", database.UserRoleAdmin)
	usable(ops)
	for name, err := range map[string]error{
		"把自己降级":   m.ChangeUserRole(ctx, m.ops, ops, 0),
		"被新管理员停用": m.ChangeUserStatus(ctx, m.operator(boss), ops, database.UserStatusDisabled),
		"被新管理员删掉": m.DeleteUser(ctx, m.operator(boss), ops),
	} {
		if !errors.Is(err, database.ErrLastActiveAdmin) {
			t.Errorf("新管理员还没设密码时，%s：%v", name, err)
		}
	}
	if u := m.get(ops); u == nil || u.Role != database.UserRoleAdmin || u.Status != database.UserStatusActive {
		t.Fatalf("%+v", u)
	}
	if err := m.ChangeUserRole(ctx, m.ops, boss, 0); err != nil {
		t.Errorf("还没设密码的那个自己可以降级：%v", err)
	}
	if err := m.ChangeUserRole(ctx, m.ops, boss, database.UserRoleAdmin); err != nil {
		t.Fatal(err)
	}
	localaccountstest.MarkPasswordSet(t, m.db, boss)
	usable(ops, boss)
	if err := m.ChangeUserRole(ctx, m.ops, ops, 0); err != nil {
		t.Errorf("他设好密码之后：%v", err)
	}
	usable(boss)
	sam := m.social("Sam", database.UserRoleAdmin)
	usable(boss, sam)
	if err := m.ChangeUserStatus(ctx, m.operator(sam), boss, database.UserStatusDisabled); err != nil {
		t.Errorf("用外部账号登录的管理员算数：%v", err)
	}
	usable(sam)
}
