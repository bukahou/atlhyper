package operations

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// 重新启用一个停用着的管理员 = 多出一个管理员，和给管理员等级一样要刚确认过是本人；普通成员、本来就启用着的、停用都不用
func TestMembers_EnablingAnAdminNeedsConfirmation(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	stale := m.ops
	stale.AuthenticatedAt = time.Now().Add(-time.Hour)
	var need *model.ReauthRequired
	for name, id := range map[string]int64{"本地": m.local("second", database.UserRoleAdmin), "外部": m.social("Sam", database.UserRoleAdmin)} {
		if err := m.ChangeUserStatus(ctx, stale, id, database.UserStatusActive); err != nil {
			t.Errorf("%s本来就启用着：%v", name, err)
		}
		if err := m.ChangeUserStatus(ctx, stale, id, database.UserStatusDisabled); err != nil {
			t.Errorf("%s停用：%v", name, err)
		}
		if err := m.ChangeUserStatus(ctx, stale, id, database.UserStatusActive); !errors.As(err, &need) || m.get(id).Status != database.UserStatusDisabled {
			t.Errorf("%s重新启用：%v，账号 %+v", name, err, m.get(id))
		}
		if err := m.ChangeUserStatus(ctx, m.ops, id, database.UserStatusActive); err != nil || m.get(id).Status != database.UserStatusActive {
			t.Errorf("%s确认过之后重新启用：%v", name, err)
		}
	}
	bob := m.local("bob", 2)
	for _, status := range []int{database.UserStatusDisabled, database.UserStatusActive} {
		if err := m.ChangeUserStatus(ctx, stale, bob, status); err != nil {
			t.Errorf("普通成员改成 %d：%v", status, err)
		}
	}
}

// 停用之前给出去的东西，重新启用之后都不能再用：网页登录（含停用的同时刚好登录进来的）、没用掉的设定码
func TestMembers_NothingComesBackAfterEnabling(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	m.programs.look = func(int64) string { return "" } // 平常的那个会顺手把登录都收回，这里正要看它们
	bob := m.local("bob", 1)
	localaccountstest.SetPassword(t, m.accounts, bob, memberPassword)
	accept := func(code *localaccounts.SetupCode) error {
		_, err := m.accounts.AcceptSetupCode(ctx, code.Username, code.Code, "another long password", localaccounts.Client{})
		return err
	}
	change := func(status int) {
		t.Helper()
		if err := m.ChangeUserStatus(ctx, m.ops, bob, status); err != nil {
			t.Fatal(err)
		}
	}
	code, err := m.IssueSetupCode(ctx, m.ops, bob, false)
	if err != nil {
		t.Fatal(err)
	}
	racing := m.get(bob) // 登录那一边：账号已经读好了，会话还没写
	change(database.UserStatusDisabled)
	if n := m.pendingCodes(bob); n != 0 {
		t.Errorf("停用之后还留着 %d 个设定码", n)
	}
	late, err := m.sessions.Start(ctx, racing, sessionByPassword)
	if err != nil {
		t.Fatal(err)
	}
	change(database.UserStatusActive)
	if left := m.alive(late.SessionID); len(left) != 0 {
		t.Error("停用的同时登录进来的那条，重新启用之后又能用了")
	}
	if accept(code) == nil {
		t.Error("停用之前给的设定码，重新启用之后又能用了")
	}
}

// 几样都去做，不因为前一样没做成就停；没做成照实说。停用那次没做成的，启用之前再做一次，还不成就不启用
func TestMembers_ShutOutDoesEverything(t *testing.T) {
	broken := &failingDiscard{}
	m, ctx := newMembers(t, func(a LocalAccounts) LocalAccounts { broken.LocalAccounts = a; return broken }), context.Background()
	m.programs.look = func(int64) string { return "" }
	bob := m.local("bob", 1)
	if _, err := m.IssueSetupCode(ctx, m.ops, bob, false); err != nil {
		t.Fatal(err)
	}
	in := m.signedIn(bob)
	locked := errors.New("db locked")
	m.kicks.err = locked
	var sessions *model.SessionsKept
	if err := m.ChangeUserStatus(ctx, m.ops, bob, database.UserStatusDisabled); !errors.As(err, &sessions) {
		t.Errorf("登录没退出成：%v", err)
	}
	if m.get(bob).Status != database.UserStatusDisabled || m.pendingCodes(bob) != 0 || len(m.programs.done) != 1 {
		t.Errorf("登录没退出成时，另外几样照做：%+v，设定码 %d 个，断开过 %v", m.get(bob), m.pendingCodes(bob), m.programs.done)
	}
	if err := m.ChangeUserStatus(ctx, m.ops, bob, database.UserStatusActive); !errors.As(err, &sessions) || m.get(bob).Status != database.UserStatusDisabled {
		t.Errorf("还是没退出成，不该启用：%v", err)
	}
	m.kicks.err, broken.err = nil, locked
	var codes *model.SetupCodesKept
	if err := m.ChangeUserStatus(ctx, m.ops, bob, database.UserStatusActive); !errors.As(err, &codes) || m.get(bob).Status != database.UserStatusDisabled {
		t.Errorf("设定码没作废成，不该启用：%v", err)
	}
	broken.err = nil
	if err := m.ChangeUserStatus(ctx, m.ops, bob, database.UserStatusActive); err != nil || len(m.alive(in)) != 0 {
		t.Errorf("都做成了：%v", err)
	}
}
