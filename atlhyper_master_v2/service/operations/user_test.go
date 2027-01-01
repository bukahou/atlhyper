package operations

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master_v2/auth/membership"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master_v2/auth/session"
)

const memberPassword = "correct horse battery"

// members 成员管理接真的 SQLite、会话与身份内核；ops 是动手的管理员
type members struct {
	*UserService
	t        *testing.T
	db       *database.DB
	sessions *session.Manager
	accounts *localaccounts.LocalAccounts
	kicks    *memberKicks
	programs *memberPrograms
	ops      model.Operator
}

// memberPrograms 记下断开与清除，做的那一刻看一眼这个人（停用没有、登录还在不在）；err 非 nil 时说没断干净
type memberPrograms struct {
	err  error
	look func(id int64) string
	done []string
}

func (p *memberPrograms) do(what string, id int64) error {
	p.done = append(p.done, what+"："+p.look(id))
	return p.err
}

func (p *memberPrograms) DisconnectAll(_ context.Context, id int64) error { return p.do("断开", id) }
func (p *memberPrograms) EraseUser(_ context.Context, id int64) error     { return p.do("清除", id) }

// memberKicks 退出登录：err 非 nil 时没退成
type memberKicks struct {
	*session.Manager
	err error
}

func (k *memberKicks) RevokeUser(ctx context.Context, id int64, reason string) (int64, error) {
	if k.err != nil {
		return 0, k.err
	}
	return k.Manager.RevokeUser(ctx, id, reason)
}

func (k *memberKicks) RevokeOthers(ctx context.Context, id int64, keep, reason string) (int64, error) {
	if k.err != nil {
		return 0, k.err
	}
	return k.Manager.RevokeOthers(ctx, id, keep, reason)
}

func newMembers(t *testing.T, wrap ...func(LocalAccounts) LocalAccounts) *members {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	mgr := session.NewSessionManager(session.Config{Secret: "operations-test-secret-placeholder", AccessTTL: 15 * time.Minute, IdleTimeout: time.Hour, MaxLifetime: 24 * time.Hour}, db.AuthSessions)
	accounts := localaccountstest.New(t, db, mgr)
	var used LocalAccounts = accounts
	for _, w := range wrap {
		used = w(used)
	}
	m := &members{t: t, db: db, sessions: mgr, accounts: accounts, kicks: &memberKicks{Manager: mgr}}
	m.programs = &memberPrograms{look: func(id int64) string {
		if u := m.get(id); u == nil || u.Status == database.UserStatusActive {
			return "账号启用着"
		}
		if n, err := mgr.RevokeUser(context.Background(), id, "test"); err != nil || n > 0 {
			return "账号停用了，登录还在"
		}
		return "账号停用了"
	}}
	m.UserService = NewUserService(db.User, m.kicks, used, m.programs, NewRecentIdentity(mgr, "google"), membership.NewMembership(db.Members), &memberMail{})
	m.ops = m.operator(m.local("ops", database.UserRoleAdmin))
	localaccountstest.MarkPasswordSet(t, db, m.ops.UserID)
	return m
}

func (m *members) local(name string, role int) int64 {
	m.t.Helper()
	return localaccountstest.Named(m.t, m.db, name, role)
}

// listed 加进名单、还没注册的，邮箱是 <name>@example.com
func (m *members) listed(name string, role int) int64 {
	m.t.Helper()
	return membershiptest.Listed(m.t, m.db, name+"@example.com", role)
}

func (m *members) operator(id int64) model.Operator {
	return model.Operator{UserID: id, Kind: database.UserKindLocal, AuthenticatedAt: time.Now()}
}

func (m *members) social(name string, role int) int64 {
	m.t.Helper()
	return membershiptest.External(m.t, m.db, membershiptest.ExternalMember{Subject: name, Name: name, Role: role})
}

func (m *members) get(id int64) *database.User {
	m.t.Helper()
	u, err := m.db.User.GetByID(context.Background(), id)
	if err != nil {
		m.t.Fatal(err)
	}
	return u
}

// 加一个管理员、发设定码、把别人改成管理员、改别人的邮箱，动手的人十分钟内要确认过是本人；
// 不知道什么时候认证的（升级前的登录、服务账号这类没有登录的）一律过不了。没过时什么都不做
func TestMembers_NeedRecentConfirmation(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	bob, sam := m.listed("bob", 1), m.listed("sam", 1)
	ago := func(d time.Duration, by model.Operator) model.Operator {
		by.AuthenticatedAt = time.Now().Add(-d)
		return by
	}
	stale := map[string]struct {
		by   model.Operator
		want model.ReauthRequired
	}{
		"过了十分钟":         {ago(11*time.Minute, m.ops), model.ReauthRequired{Method: model.ReauthPassword}},
		"不知道什么时候认证的":    {model.Operator{UserID: m.ops.UserID, Kind: database.UserKindLocal}, model.ReauthRequired{Method: model.ReauthPassword}},
		"经外部账号登录、过了十分钟": {ago(time.Hour, model.Operator{UserID: m.ops.UserID, Kind: database.UserKindSocial, Upstream: "google"}), model.ReauthRequired{Method: model.ReauthExternal, Provider: "google"}},
		"服务账号":          {model.Operator{UserID: m.ops.UserID, Kind: database.UserKindService}, model.ReauthRequired{Method: model.ReauthPassword}},
		"没有这个人":         {model.Operator{AuthenticatedAt: time.Now()}, model.ReauthRequired{Method: model.ReauthPassword}},
	}
	attempts := map[string]func(by model.Operator) error{
		"加一个管理员": func(by model.Operator) error {
			_, err := m.AddMembers(ctx, by, []string{"newbie@example.com"}, database.UserRoleAdmin)
			return err
		},
		"发设定码":  func(by model.Operator) error { _, err := m.IssueSetupCode(ctx, by, bob); return err },
		"改成管理员": func(by model.Operator) error { return m.ChangeUserRole(ctx, by, bob, database.UserRoleAdmin) },
		"改邮箱":   func(by model.Operator) error { return m.ChangeMemberEmail(ctx, by, sam, "sam@new.example") },
	}
	for who, s := range stale {
		for what, attempt := range attempts {
			var required *model.ReauthRequired
			if err := attempt(s.by); !errors.As(err, &required) || *required != s.want {
				t.Errorf("%s · %s：%v", who, what, err)
			}
		}
	}
	if people, _ := m.db.User.ListPeople(ctx); len(people) != 3 || m.get(bob).Role != 1 || m.get(sam).Email != "sam@example.com" {
		t.Errorf("没过时什么都不该做：%d 个人，bob %+v，sam %+v", len(people), m.get(bob), m.get(sam))
	}
	for what, attempt := range attempts { // 阳性对照：刚确认过的都行
		if err := attempt(m.ops); err != nil {
			t.Errorf("%s：%v", what, err)
		}
	}
	// 加普通成员、给不到管理员的等级、解锁、停用不用确认
	carol := m.local("carol", 1)
	old := ago(time.Hour, m.ops)
	_, err := m.AddMembers(ctx, old, []string{"dora@example.com"}, 2)
	for what, err := range map[string]error{"加普通成员": err, "改成 2 级": m.ChangeUserRole(ctx, old, carol, 2), "解锁": m.UnlockUser(ctx, old, carol), "停用": m.ChangeUserStatus(ctx, old, carol, 0)} {
		if err != nil {
			t.Errorf("%s：%v", what, err)
		}
	}
}

// 设定码只给还没注册的（管理员等级的也行）：不能发给自己、已经注册过的、用外部账号登录的；服务账号不归这里管
func TestMembers_SetupCodeOnlyForTheUnregistered(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	carol, dana := m.local("carol", 1), m.social("Dana", 1)
	bot := &database.User{Username: "ci-bot", Status: 1}
	if err := m.db.ServiceAccount.Create(ctx, bot); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		id     int64
		reason model.MemberProtection
	}{"自己": {m.ops.UserID, model.ProtectedSelf}, "已经注册过的": {carol, model.ProtectedRegistered}, "用外部账号登录的": {dana, model.ProtectedSocial}} {
		var protected *model.MemberProtected
		if _, err := m.IssueSetupCode(ctx, m.ops, c.id); !errors.As(err, &protected) || protected.Reason != c.reason {
			t.Errorf("%s：%v", name, err)
		}
	}
	for name, id := range map[string]int64{"服务账号": bot.ID, "没有的编号": 999} {
		if _, err := m.IssueSetupCode(ctx, m.ops, id); !errors.Is(err, database.ErrUserNotFound) {
			t.Errorf("%s：%v", name, err)
		}
	}
	for _, id := range []int64{m.listed("bob", 2), m.listed("second", database.UserRoleAdmin)} {
		if code, err := m.IssueSetupCode(ctx, m.ops, id); err != nil || code.Code == "" {
			t.Errorf("还没注册的可以：%v", err)
		}
	}
}

// 给普通成员发过的码，在他成了管理员之后不能再用；没作废成算失败、说得出来，可以再做一次
func TestMembers_PromotionKillsPendingCodes(t *testing.T) {
	broken := &failingDiscard{}
	m := newMembers(t, func(a LocalAccounts) LocalAccounts { broken.LocalAccounts = a; return broken })
	ctx := context.Background()
	bob := m.listed("bob", 1)
	code, err := m.IssueSetupCode(ctx, m.ops, bob)
	if err != nil {
		t.Fatal(err)
	}
	broken.err = errors.New("db locked")
	var kept *model.SetupCodesKept
	if err := m.ChangeUserRole(ctx, m.ops, bob, database.UserRoleAdmin); !errors.As(err, &kept) || m.get(bob).Role != database.UserRoleAdmin {
		t.Fatalf("没作废成要照实说：%v", err)
	}
	broken.err = nil
	if err := m.ChangeUserRole(ctx, m.ops, bob, database.UserRoleAdmin); err != nil {
		t.Fatalf("再做一次（等级已经是了，仍要作废）：%v", err)
	}
	if _, err := m.accounts.AcceptSetupCode(ctx, code.Username, code.Code, "taken over by code", localaccounts.Client{}); !errors.Is(err, localaccount.CodeInvalidCode) {
		t.Errorf("拿以前的码变成了管理员：%v", err)
	}
}

type failingDiscard struct {
	LocalAccounts
	err error
}

func (f *failingDiscard) DiscardSetupCodes(ctx context.Context, id int64) error {
	if f.err != nil {
		return f.err
	}
	return f.LocalAccounts.DiscardSetupCodes(ctx, id)
}

// 发码、凭码设口令，与本人用外部账号来注册，并发很多轮：一行只归一个 —— 外部账号占到了，口令就登不进来；口令先设好了，外部账号就占不到
func TestMembers_SetupCodeRacingExternalAccount(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	roster, byPassword, byExternal := membership.NewMembership(m.db.Members), 0, 0
	for round := range 40 {
		name := "member-" + string(rune('a'+round/26)) + string(rune('a'+round%26))
		id := m.listed(name, 1)
		code, err := m.IssueSetupCode(ctx, m.ops, id)
		if err != nil {
			t.Fatal(err)
		}
		var acceptErr, claimErr error
		var wg sync.WaitGroup
		wg.Go(func() {
			var set *localaccounts.PasswordSet
			if set, acceptErr = m.accounts.AcceptSetupCode(ctx, code.Username, code.Code, memberPassword, localaccounts.Client{}); acceptErr == nil && set.SignedIn == nil {
				acceptErr = errors.New("口令设好了，没登录上")
			}
		})
		wg.Go(func() {
			time.Sleep(time.Duration(round) * time.Millisecond) // 算一次口令哈希几十毫秒：从它开始之前错到它结束之后
			claimErr = roster.InTx(ctx, func(on database.Queryer) error {
				return roster.RegisterExternal(ctx, on, name+"@example.com", &database.SocialUser{InternalID: "k-" + name, Upstream: "google"},
					&database.SocialIdentity{Issuer: "https://id.example.com", Subject: name})
			})
		})
		wg.Wait()
		_, signInErr := m.accounts.SignIn(ctx, name+"@example.com", memberPassword, localaccounts.Client{})
		switch kind := m.get(id).Kind; {
		case acceptErr == nil && claimErr != nil && signInErr == nil && kind == database.UserKindLocal:
			byPassword++
		case acceptErr != nil && claimErr == nil && signInErr != nil && kind == database.UserKindSocial:
			byExternal++
		default:
			t.Errorf("第 %d 轮：是 %s，设口令 %v，外部账号 %v，拿口令登录 %v", round, kind, acceptErr, claimErr, signInErr)
		}
	}
	t.Logf("口令占到 %d 次，外部账号占到 %d 次", byPassword, byExternal)
}

// promoteBetween 判断与发码之间把他提成管理员
type promoteBetween struct {
	LocalAccounts
	promote func()
}

func (p *promoteBetween) IssueSetupCode(ctx context.Context, actor, id int64, revokeNow bool) (*localaccounts.SetupCode, error) {
	p.promote()
	return p.LocalAccounts.IssueSetupCode(ctx, actor, id, revokeNow)
}

// 判断时还是普通成员、发出来时已经是管理员：码不交出去
func TestMembers_PromotedWhileIssuing(t *testing.T) {
	between := &promoteBetween{}
	m := newMembers(t, func(a LocalAccounts) LocalAccounts { between.LocalAccounts = a; return between })
	ctx := context.Background()
	bob := m.listed("bob", 1)
	between.promote = func() {
		if err := m.ChangeUserRole(ctx, m.ops, bob, database.UserRoleAdmin); err != nil {
			t.Error(err)
		}
	}
	var protected *model.MemberProtected
	if code, err := m.IssueSetupCode(ctx, m.ops, bob); !errors.As(err, &protected) || protected.Reason != model.ProtectedAdmin || code != nil {
		t.Errorf("%+v %v", code, err)
	}
	var pending int
	if err := m.db.Conn.QueryRow(`SELECT COUNT(*) FROM idp_local_codes WHERE consumed_at IS NULL`).Scan(&pending); err != nil || pending != 0 {
		t.Errorf("还留着 %d 个没用掉的码 %v", pending, err)
	}
}

// 停用账号：这个用户的全部网页登录立刻作废（重新启用也不复活）；只改等级不动登录
func TestMembers_DisableRevokesAllSessions(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	bob := m.local("bob", 1)
	a, _ := m.sessions.Start(ctx, m.get(bob), session.SignIn{Method: database.AuthMethodPassword})
	b, _ := m.sessions.Start(ctx, m.get(bob), session.SignIn{Method: database.AuthMethodOIDC})
	if err := m.ChangeUserRole(ctx, m.ops, bob, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := m.sessions.VerifyAccessToken(ctx, a.AccessToken); err != nil {
		t.Errorf("只改等级不动登录：%v", err)
	}
	for _, status := range []int{0, 1} {
		if err := m.ChangeUserStatus(ctx, m.ops, bob, status); err != nil {
			t.Fatal(err)
		}
	}
	for _, tok := range []*session.Tokens{a, b} {
		if _, err := m.sessions.VerifyAccessToken(ctx, tok.AccessToken); !errors.Is(err, session.ErrSessionEnded) {
			t.Errorf("停用过的账号，原来的登录都作废：%v", err)
		}
		if _, err := m.sessions.Refresh(ctx, tok.RefreshToken); !errors.Is(err, session.ErrSessionEnded) {
			t.Errorf("刷新令牌也作废：%v", err)
		}
	}
}

// 只剩两个管理员时，两人同时把对方降级、停用、删掉（本地的与第三方的）很多轮：只成一个，总还剩一个启用中的
func TestMembers_TwoAdminsAtOnce(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	actions := []func(by model.Operator, id int64) error{
		func(by model.Operator, id int64) error { return m.ChangeUserRole(ctx, by, id, 1) },
		func(by model.Operator, id int64) error { return m.ChangeUserStatus(ctx, by, id, 0) },
		func(by model.Operator, id int64) error { return m.DeleteUser(ctx, by, id) },
	}
	if _, err := m.db.Conn.Exec(`UPDATE users SET role = 1`); err != nil {
		t.Fatal(err)
	}
	for round := range 45 {
		name := string(rune('a'+round/26)) + string(rune('a'+round%26))
		x := m.operator(m.local("left-"+name, database.UserRoleAdmin))
		create := m.local
		if round%2 == 1 {
			create = m.social
		}
		y := m.operator(create("right-"+name, database.UserRoleAdmin))
		localaccountstest.MarkPasswordSet(t, m.db, x.UserID)
		if round%2 == 0 {
			localaccountstest.MarkPasswordSet(t, m.db, y.UserID)
		}
		act := actions[round%3]
		errs := make([]error, 2)
		var wg sync.WaitGroup
		wg.Go(func() { errs[0] = act(x, y.UserID) })
		wg.Go(func() { errs[1] = act(y, x.UserID) })
		wg.Wait()
		people, _ := m.db.User.ListPeople(ctx)
		active := 0
		for _, u := range people {
			if u.Role == database.UserRoleAdmin && u.Status == 1 {
				active++
			}
		}
		if active != 1 || (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("第 %d 轮：剩 %d 个启用中的管理员，%v / %v", round, active, errs[0], errs[1])
		}
		if loser := errors.Join(errs...); !errors.Is(loser, database.ErrLastActiveAdmin) {
			t.Fatalf("第 %d 轮没成的那个：%v", round, loser)
		}
		if _, err := m.db.Conn.Exec(`UPDATE users SET role = 1`); err != nil {
			t.Fatal(err)
		}
	}
}

// 删人：本地账号的口令与码一起清，第三方账号的外部身份一起删；不能删自己；没有这个人
func TestMembers_Delete(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	bob, dana := localaccountstest.Member(t, m.db, m.accounts, "bob", memberPassword, 1), m.social("Dana", 1)
	for name, id := range map[string]int64{"本地": bob, "第三方": dana} {
		if err := m.DeleteUser(ctx, m.ops, id); err != nil || m.get(id) != nil {
			t.Errorf("%s：%v", name, err)
		}
		if err := m.DeleteUser(ctx, m.ops, id); !errors.Is(err, database.ErrUserNotFound) {
			t.Errorf("%s再删一次：%v", name, err)
		}
	}
	if holders, _ := m.db.LocalAccount.PasswordHolders(ctx); len(holders) != 1 || !holders[m.ops.UserID] {
		t.Errorf("口令没清：%v", holders)
	}
	var passwords int
	if err := m.db.Conn.QueryRow(`SELECT COUNT(*) FROM idp_local_passwords`).Scan(&passwords); err != nil || passwords != 1 {
		t.Errorf("口令的表里应当只剩动手的人，还有 %d 行 %v", passwords, err)
	}
	var protected *model.MemberProtected
	if err := m.DeleteUser(ctx, m.ops, m.ops.UserID); !errors.As(err, &protected) {
		t.Errorf("删自己：%v", err)
	}
}

// 停用、重新启用、删除都断开他连着的外部程序：停用之后才断、启用之前先断、删之前先停用。
// 没断干净是失败，可以再做一次；停在半路时账号一定是停用着的
func TestMembers_ProgramsAreCutToo(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	kept := func(what string, err error) {
		t.Helper()
		var failure *model.ProgramsKept
		if !errors.As(err, &failure) {
			t.Errorf("%s：没断干净要照实说，得到 %v", what, err)
		}
	}
	did := func(what string, want ...string) {
		t.Helper()
		if !slices.Equal(m.programs.done, want) {
			t.Errorf("%s：做了 %q，应为 %q", what, m.programs.done, want)
		}
		m.programs.done = nil
	}
	for name, id := range map[string]int64{"本地账号": m.local("bob", 1), "用外部账号登录的": m.social("Dana", 1)} {
		if _, err := m.sessions.Start(ctx, m.get(id), session.SignIn{Method: database.AuthMethodPassword}); err != nil {
			t.Fatal(err)
		}
		m.programs.err = errors.New("db locked")
		kept(name+"停用", m.ChangeUserStatus(ctx, m.ops, id, database.UserStatusDisabled))
		did(name+"停用", "断开：账号停用了")
		kept(name+"重新启用", m.ChangeUserStatus(ctx, m.ops, id, database.UserStatusActive))
		did(name+"重新启用", "断开：账号停用了")
		if m.get(id).Status != database.UserStatusDisabled {
			t.Errorf("%s：没断干净就启用了，它们又能用了", name)
		}
		m.programs.err = nil
		if err := m.ChangeUserStatus(ctx, m.ops, id, database.UserStatusActive); err != nil || m.get(id).Status != database.UserStatusActive {
			t.Errorf("%s重新启用：%v", name, err)
		}
		did(name+"重新启用", "断开：账号停用了")
		if err := m.ChangeUserStatus(ctx, m.ops, id, database.UserStatusActive); err != nil {
			t.Errorf("%s本来就启用着：%v", name, err)
		}
		did(name + "本来就启用着")

		m.programs.err = errors.New("db locked")
		kept(name+"删除", m.DeleteUser(ctx, m.ops, id))
		did(name+"删除", "清除：账号停用了")
		if u := m.get(id); u == nil || u.Status != database.UserStatusDisabled {
			t.Errorf("%s：没清干净时应停在停用，%+v", name, u)
		}
		m.programs.err = nil
		if err := m.DeleteUser(ctx, m.ops, id); err != nil || m.get(id) != nil {
			t.Errorf("%s再删一次：%v", name, err)
		}
		did(name+"再删一次", "清除：账号停用了")
	}
	// 最后一个管理员动不得：什么都不断
	second := m.local("second", database.UserRoleAdmin)
	localaccountstest.MarkPasswordSet(t, m.db, second)
	if err := m.ChangeUserStatus(ctx, m.operator(second), m.ops.UserID, database.UserStatusDisabled); err != nil {
		t.Fatal(err)
	}
	m.programs.done = nil
	if err := m.DeleteUser(ctx, m.ops, second); !errors.Is(err, database.ErrLastActiveAdmin) {
		t.Errorf("删最后一个启用中的管理员：%v", err)
	}
	did("删最后一个启用中的管理员")
}
