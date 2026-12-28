package localaccounts

import (
	"context"
	"errors"
	"testing"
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

func (s *stuckSessions) RevokeOthers(ctx context.Context, userID int64, keepID, reason string) (int64, error) {
	if s.stuck {
		return 0, errors.New("database is locked")
	}
	return s.Sessions.RevokeOthers(ctx, userID, keepID, reason)
}

// 口令换好了、以前的登录没退出成（内核只记一条事件，不报错）：三处都照实交出来，外部程序照样去断；退出成了的不说
func TestSessionsKept_IsReported(t *testing.T) {
	ctx, s := context.Background(), &stuckSessions{}
	r := newRig(t, func(c *Config) { s.Sessions = c.Sessions; c.Sessions = s })
	id := r.member("alice", "correct horse battery")
	thief := r.signIn("alice", "correct horse battery", Client{})
	here := r.signIn("alice", "correct horse battery", Client{})
	check := func(what string, kept bool) {
		t.Helper()
		if kept != s.stuck || r.alive(thief) != s.stuck {
			t.Errorf("%s：说没退出成 = %v，以前的登录还能用 = %v，应当都是 %v", what, kept, r.alive(thief), s.stuck)
		}
	}
	s.stuck, r.replaced = true, nil
	changed, err := r.ChangePassword(ctx, Login{UserID: id, SessionID: here.Tokens.SessionID}, "correct horse battery", "a brand new password", Client{})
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
