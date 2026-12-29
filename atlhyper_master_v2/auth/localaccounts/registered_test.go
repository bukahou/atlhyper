package localaccounts

import (
	"context"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master_v2/auth/membership"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master_v2/database"
)

// 名单里只有邮箱的人：凭设定码设好口令就算注册过，之后用邮箱登录（大小写不论）；锁住了能解开，成员页看得到锁到什么时候
func TestFirstPassword_Registers(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	id := membershiptest.Listed(t, r.db, "alice@example.com", 2)
	_, err := r.SignIn(ctx, "alice@example.com", "", Client{})
	wantCode(t, "还没注册", err, localaccount.CodeInvalidCredentials)
	code, err := r.IssueSetupCode(ctx, 1, id, false)
	if err != nil || code.Username != "alice@example.com" {
		t.Fatalf("登录名是邮箱：%+v %v", code, err)
	}
	if u, _ := r.db.User.GetByID(ctx, id); u.RegisteredAt != nil {
		t.Error("只发了码，还不算注册")
	}
	if set, err := r.AcceptSetupCode(ctx, code.Username, code.Code, "correct horse battery", Client{}); err != nil || set.SignedIn == nil {
		t.Fatalf("%+v %v", set, err)
	}
	if u, _ := r.db.User.GetByID(ctx, id); u.RegisteredAt == nil || !u.CanSignIn() {
		t.Errorf("设好口令之后 %+v", u)
	}
	r.signIn("Alice@Example.com", "correct horse battery", Client{})
	if u, err := r.FindByLoginName(ctx, " ALICE@example.com"); err != nil || u == nil || u.ID != id {
		t.Errorf("审计按填的名字找人：%+v %v", u, err)
	}

	for range r.Rules().LockThreshold {
		_, _ = r.SignIn(ctx, "ALICE@example.com", "wrong", Client{})
	}
	users, _ := r.db.User.ListPeople(ctx)
	if states, err := r.States(ctx, users); err != nil || !states[id].HasPassword || !states[id].LockedUntil.After(r.at) {
		t.Errorf("锁住了：%+v %v", states, err)
	}
	if err := r.Unlock(ctx, 1, users[0]); err != nil {
		t.Fatal(err)
	}
	r.signIn("alice@example.com", "correct horse battery", Client{})
}

// 设口令的同时那一行给外部账号占走了：口令不算、码当成作废，不留下一个登得进去的口令
func TestFirstPassword_LosesToExternalAccount(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	id := membershiptest.Listed(t, r.db, "alice@example.com", 1)
	code, err := r.IssueSetupCode(ctx, 1, id, false)
	if err != nil {
		t.Fatal(err)
	}
	r.cfg.Roster = justBefore{membership.NewMembership(r.db.Members), func(userID int64) error {
		_, err := r.db.Conn.Exec(`UPDATE users SET kind = 'social', registered_at = '2026-12-01T00:00:00Z' WHERE id = ?`, userID)
		return err
	}}
	racing := must(NewLocalAccounts(r.cfg))
	_, err = racing.AcceptSetupCode(ctx, code.Username, code.Code, "correct horse battery", Client{})
	wantCode(t, "给外部账号占走了", err, localaccount.CodeInvalidCode)
	var left int
	if err := r.db.Conn.QueryRow(`SELECT COUNT(*) FROM idp_local_passwords WHERE password_hash <> ''`).Scan(&left); err != nil || left != 0 {
		t.Errorf("还留着 %d 个口令 %v", left, err)
	}
}

// justBefore 口令已经写进去、占住那一行之前，另有人动了它
type justBefore struct {
	Roster
	do func(userID int64) error
}

func (j justBefore) RegisterLocal(ctx context.Context, on database.Queryer, userID int64, email string) error {
	if err := j.do(userID); err != nil {
		return err
	}
	return j.Roster.RegisterLocal(ctx, on, userID, email)
}

// 注册的时间没记上（写到一半断了）：口令照样设好了，下一次登录时补上
func TestFirstPassword_RegistrationIsMadeUpAtSignIn(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	id := membershiptest.Listed(t, r.db, "alice@example.com", 1)
	r.setPassword(id, "correct horse battery")
	if _, err := r.db.Conn.Exec(`UPDATE users SET registered_at = NULL`); err != nil {
		t.Fatal(err)
	}
	r.signIn("alice@example.com", "correct horse battery", Client{})
	if u, _ := r.db.User.GetByID(ctx, id); u.RegisteredAt == nil {
		t.Error("登得进来就是注册过")
	}
}

// 以前起的账号名里带 @ 的照样登得进来；和别人的邮箱一样时，那个名字归邮箱的主人
func TestSignIn_OldNamesWithAt(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	old := r.member("bob@corp", "correct horse battery")
	if in := r.signIn("bob@corp", "correct horse battery", Client{}); in.Tokens.User.ID != old {
		t.Errorf("%+v", in.Tokens.User)
	}
	r.member("alice@example.com", "somebody else's one")
	alice := membershiptest.Listed(t, r.db, "alice@example.com", 1)
	r.setPassword(alice, "correct horse battery")
	if in := r.signIn("alice@example.com", "correct horse battery", Client{}); in.Tokens.User.ID != alice {
		t.Errorf("%+v", in.Tokens.User)
	}
	_, err := r.SignIn(ctx, "alice@example.com", "somebody else's one", Client{})
	wantCode(t, "账号名和别人的邮箱一样", err, localaccount.CodeInvalidCredentials)
}
