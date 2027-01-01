package externallogin

import (
	"context"
	"errors"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/federation"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/membership"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
)

// recorded 记下并回来的次数；别的不管
type recorded struct{ rejoined int }

func (*recorded) SignedIn(context.Context, *database.User)                         {}
func (*recorded) Refused(context.Context, *database.User, string)                  {}
func (r *recorded) Rejoined(context.Context, *database.User, *membership.Rejoined) { r.rejoined++ }

// 每次登录都核对邮箱：一样就进；没取到时不放行、也不动他以前的登录；查名单出错时同样；真的换了、没有了才断
func TestRecheckEmail(t *testing.T) {
	db := openTestDB(t)
	id := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "alice", Role: 1})
	bare := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "bare", Role: 1})
	if _, err := db.Conn.Exec(`UPDATE users SET email = NULL WHERE id = ?`, bare); err != nil { // 有名单之前建的，上游从来没给过邮箱
		t.Fatal(err)
	}
	for what, c := range map[string]struct {
		id     int64
		came   account.UpstreamIdentity
		reason string
		cut    bool
	}{
		"一样":          {id, account.UpstreamIdentity{Email: "ALICE@example.com", EmailVerified: true}, "", false},
		"一样，这次没说验证过":  {id, account.UpstreamIdentity{Email: "alice@example.com"}, "", false},
		"没取到":         {id, account.UpstreamIdentity{ProfileIncomplete: true}, federation.ReasonUpstream, false},
		"对方说他没有邮箱了":   {id, account.UpstreamIdentity{}, ReasonEmailChanged, true},
		"换了":          {id, account.UpstreamIdentity{Email: "new@example.com", EmailVerified: true}, ReasonEmailChanged, true},
		"名单上与上游都没有邮箱": {bare, account.UpstreamIdentity{}, "", false},
		"名单上没有邮箱，上游给了一个": {bare, account.UpstreamIdentity{Email: "bare@example.com", EmailVerified: true}, ReasonEmailChanged, true},
	} {
		cut := false
		m := &ExternalLogin{cfg: Config{Members: membership.NewMembership(db.Members), Recorder: &recorded{},
			SignOut: func(context.Context, int64) error { cut = true; return nil }}}
		user, err := db.User.GetByID(t.Context(), c.id)
		if err != nil {
			t.Fatal(err)
		}
		if reason, audited := m.recheckEmail(t.Context(), user, federation.UpstreamSignIn{Upstream: "google", Identity: c.came}); reason != c.reason || audited != c.reason || cut != c.cut {
			t.Errorf("%s：原因 %q（审计 %q）、断了没有 %v，应为 %q %v", what, reason, audited, cut, c.reason, c.cut)
		}
	}
}

// 查名单出错：不放他进来，也不当成「不在名单里」去断他的登录
func TestRecheckEmail_ListUnavailable(t *testing.T) {
	db := openTestDB(t)
	id := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "alice", Role: 1})
	user, _ := db.User.GetByID(t.Context(), id)
	m := &ExternalLogin{cfg: Config{Members: brokenList{}, Recorder: &recorded{}, SignOut: func(context.Context, int64) error {
		t.Error("没查成就断了他的登录")
		return nil
	}}}
	if reason, _ := m.recheckEmail(t.Context(), user, federation.UpstreamSignIn{Identity: account.UpstreamIdentity{Email: "new@example.com", EmailVerified: true}}); reason != federation.ReasonInternal {
		t.Errorf("原因 %q", reason)
	}
}

type brokenList struct{ Members }

func (brokenList) InTx(context.Context, func(database.Queryer) error) error {
	return errors.New("db locked")
}
