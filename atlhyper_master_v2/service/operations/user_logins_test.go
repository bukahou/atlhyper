package operations

import (
	"context"
	"errors"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/session"
)

var sessionByPassword = session.SignIn{Method: database.AuthMethodPassword}

// pendingCodes 他没用掉的设定码有几个
func (m *members) pendingCodes(id int64) (n int) {
	m.t.Helper()
	if err := m.db.Conn.QueryRow(`SELECT COUNT(*) FROM idp_local_codes WHERE subject = CAST(? AS TEXT)`, id).Scan(&n); err != nil {
		m.t.Fatal(err)
	}
	return n
}

// signedIn 这个人登录一次，返回会话编号
func (m *members) signedIn(id int64) string {
	m.t.Helper()
	tokens, err := m.sessions.Start(context.Background(), m.get(id), sessionByPassword)
	if err != nil {
		m.t.Fatal(err)
	}
	return tokens.SessionID
}

// alive 这几条登录里还能用的
func (m *members) alive(ids ...string) (alive []string) {
	m.t.Helper()
	for _, id := range ids {
		s, _, err := m.db.AuthSessions.GetWithUser(context.Background(), id)
		if err != nil {
			m.t.Fatal(err)
		}
		if s != nil && s.RevokedAt == nil {
			alive = append(alive, id)
		}
	}
	return alive
}

// 两种账号都一样：本人退出别处的，手里这条留着；管理员退出全部。别人的不动，连着的外部程序在登录退出之后断开
func TestMembers_EndLogins(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	order := ""
	m.programs.look = func(id int64) string {
		if n, err := m.sessions.RevokeUser(ctx, id, "test"); err != nil || n > 1 {
			return "登录还在"
		}
		return "登录退出了"
	}
	for name, id := range map[string]int64{"本地": m.local("alice", 1), "外部": m.social("Bob", 1)} {
		here, there, elsewhere, other := m.signedIn(id), m.signedIn(id), m.signedIn(id), m.signedIn(m.ops.UserID)
		ended, err := m.EndOtherLogins(ctx, id, here)
		if err != nil || *ended != (model.EndedLogins{Sessions: 2}) {
			t.Errorf("%s：退出别处 %+v %v", name, ended, err)
		}
		here = m.signedIn(id) // 上面的 look 把留着的那条也收了，换一条
		order += m.programs.done[len(m.programs.done)-1] + "；"
		if got := m.alive(there, elsewhere, other); !slices.Equal(got, []string{other}) {
			t.Errorf("%s：退出别处之后还在的 %v", name, got)
		}
		if ended, err = m.EndMemberLogins(ctx, m.ops, id); err != nil || ended.Sessions != 1 || ended.ProgramsKept {
			t.Errorf("%s：管理员退出全部 %+v %v", name, ended, err)
		}
		if got := m.alive(here, other); !slices.Equal(got, []string{other}) || m.get(id).Status != database.UserStatusActive {
			t.Errorf("%s：管理员退出全部之后还在的 %v，账号 %+v", name, got, m.get(id))
		}
	}
	if order != "断开：登录退出了；断开：登录退出了；" {
		t.Errorf("次序 %q", order)
	}
}

// 不能对自己；没有这个人；登录没退出成时照实说，也不去断开程序（再做一次时一起断）；程序没断干净写在结果里
func TestMembers_EndLoginsRefusedOrIncomplete(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	alice := m.local("alice", 1)
	here, there := m.signedIn(alice), m.signedIn(alice)
	var protected *model.MemberProtected
	if _, err := m.EndMemberLogins(ctx, m.ops, m.ops.UserID); !errors.As(err, &protected) || protected.Reason != model.ProtectedSelf {
		t.Errorf("对自己：%v", err)
	}
	if _, err := m.EndMemberLogins(ctx, m.ops, 9999); !errors.Is(err, database.ErrUserNotFound) {
		t.Errorf("没有这个人：%v", err)
	}
	m.kicks.err = errors.New("database is locked")
	var kept *model.SessionsKept
	if _, err := m.EndOtherLogins(ctx, alice, here); !errors.As(err, &kept) {
		t.Errorf("本人：%v", err)
	}
	if _, err := m.EndMemberLogins(ctx, m.ops, alice); !errors.As(err, &kept) || len(m.programs.done) != 0 {
		t.Errorf("管理员：%v；断开过 %v", err, m.programs.done)
	}
	m.kicks.err, m.programs.err = nil, errors.New("disk I/O error")
	if ended, err := m.EndOtherLogins(ctx, alice, here); err != nil || *ended != (model.EndedLogins{Sessions: 1, ProgramsKept: true}) {
		t.Errorf("程序没断干净：%+v %v", ended, err)
	}
	if got := m.alive(there); len(got) != 0 {
		t.Error("别处的登录还在")
	}
}

// 做到一半不随请求取消：关掉页面也做完
func TestMembers_EndLoginsOutlivesTheRequest(t *testing.T) {
	m := newMembers(t)
	alice := m.local("alice", 1)
	here, there := m.signedIn(alice), m.signedIn(alice)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if ended, err := m.EndOtherLogins(gone, alice, here); err != nil || ended.Sessions != 1 || len(m.alive(there)) != 0 {
		t.Errorf("%+v %v", ended, err)
	}
}
