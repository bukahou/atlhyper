package localaccounts

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
)

// stuckSessions 作废登录：stuck 时没做成
type stuckSessions struct {
	Sessions
	stuck bool
}

func (s *stuckSessions) RevokeUser(ctx context.Context, userID int64, reason string) (int64, error) {
	if s.stuck {
		return 0, errors.New("database is locked")
	}
	return s.Sessions.RevokeUser(ctx, userID, reason)
}

// 口令换好了、以前的登录没退出成（内核只记一条事件，不报错）：三处都照实交出来，外部程序照样去断；退出成了的不说
func TestSessionsKept_IsReported(t *testing.T) {
	ctx, s := context.Background(), &stuckSessions{}
	r := newRig(t, func(c *Config) { s.Sessions = c.Sessions; c.Sessions = s })
	id := r.member("alice", "correct horse battery")
	thief := r.signIn("alice", "correct horse battery", Client{})
	check := func(what string, kept bool) {
		t.Helper()
		if kept != s.stuck || r.alive(thief) != s.stuck {
			t.Errorf("%s：说没退出成 = %v，以前的登录还能用 = %v，应当都是 %v", what, kept, r.alive(thief), s.stuck)
		}
	}
	s.stuck, r.replaced = true, nil
	changed, err := r.ChangePassword(ctx, id, PasswordProof{Current: "correct horse battery"}, "a brand new password", Client{})
	if err != nil {
		t.Fatal(err)
	}
	check("改口令", changed.SessionsKept)
	code, _ := r.IssueSetupCode(ctx, 0, id, false)
	check("发码（忘了密码，本来就不退出）", !code.SessionsKept)
	set, err := r.AcceptSetupCode(ctx, code.Username, code.Code, "yet another password", Client{})
	if err != nil {
		t.Fatal(err)
	}
	check("凭码设口令", set.SessionsKept)
	stolen, err := r.IssueSetupCode(ctx, 0, id, true)
	if err != nil {
		t.Fatal(err)
	}
	check("怀疑被盗", stolen.SessionsKept)
	if len(r.replaced) != 3 {
		t.Errorf("外部程序断开了 %d 次，应为 3", len(r.replaced))
	}
	s.stuck = false
	if stolen, err = r.IssueSetupCode(ctx, 0, id, true); err != nil || stolen.EndedSessions == 0 {
		t.Fatalf("%+v %v", stolen, err)
	}
	check("再来一次", stolen.SessionsKept)
}

// 凭邮箱里的码设口令也一样：设第一个（口令被命令收回过、那次登录没退出成）与忘了密码，都把以前的登录退掉，没退成的照实说
func TestSessionsKept_SetByMailCode(t *testing.T) {
	ctx, s, m := context.Background(), &stuckSessions{}, &mailbox{}
	r := newRig(t, func(c *Config) { s.Sessions = c.Sessions; c.Sessions, c.Mail = s, m })
	id := membershiptest.Listed(t, r.db, "alice@example.com", 1)
	set := func(what string, kept bool) *SignedIn {
		t.Helper()
		r.at = r.at.Add(11 * time.Minute)
		done, err := r.SetPasswordByCode(ctx, "alice@example.com", r.codeFor(m, "alice@example.com"), "password for "+what, Client{})
		if err != nil || done.SignedIn == nil || done.SessionsKept != kept {
			t.Fatalf("%s：%+v %v", what, done, err)
		}
		return done.SignedIn
	}
	thief := set("the first time", false)
	for _, takenBack := range []bool{true, false} { // 现在没有口令：设第一个；有口令：忘了密码
		s.stuck = true
		if takenBack {
			if _, err := r.IssueSetupCode(ctx, 0, id, true); err != nil {
				t.Fatal(err)
			}
		}
		set("a stuck database", true)
		if takenBack { // 再收回一次，下面设的还是第一个
			if _, err := r.IssueSetupCode(ctx, 0, id, true); err != nil {
				t.Fatal(err)
			}
		}
		if !r.alive(thief) {
			t.Fatal("对照：以前的登录该还在")
		}
		s.stuck = false
		here := set("a good one", false)
		if r.alive(thief) || !r.alive(here) {
			t.Errorf("口令收回过 = %v：以前的登录还能用 = %v，这一台 = %v", takenBack, r.alive(thief), r.alive(here))
		}
		thief = here
	}
}
