package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 加成员：逐个回结果，次序同填的；已经在名单里的（注册没注册都算）不动；同一个填了两遍只加一次
func TestAddMembers(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	dana := m.social("dana", 2)
	got, err := m.AddMembers(ctx, m.ops, []string{" Zhao@Example.com ", "not an address", "DANA@example.com", "zhao@example.com", "Wang <wang@example.com>", "wang@localhost", "wang@example.com"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := []model.MemberAdded{{Email: "zhao@example.com", Result: "added"}, {Email: "not an address", Result: "invalid"}, {Email: "dana@example.com", Result: "listed"},
		{Email: "zhao@example.com", Result: "listed"}, {Email: "Wang <wang@example.com>", Result: "invalid"}, {Email: "wang@localhost", Result: "invalid"}, {Email: "wang@example.com", Result: "added"}}; !slices.Equal(got, want) {
		t.Errorf("得到 %+v\n应为 %+v", got, want)
	}
	if u := m.get(dana); u.Role != 2 || u.RegisteredAt == nil {
		t.Errorf("已经在名单里的被改了：%+v", u)
	}
	zhao, _ := m.db.Members.FindByEmail(ctx, m.db.Conn, "zhao@example.com")
	if zhao == nil || zhao.Role != 1 || zhao.AddedBy != "ops" || zhao.AddedByID != m.ops.UserID || zhao.RegisteredAt != nil {
		t.Errorf("%+v", zhao)
	}
	many := slices.Repeat([]string{"x@example.com"}, model.MaxMembersPerAdd+1)
	for what, c := range map[string]struct {
		emails []string
		role   int
		field  string
	}{"一个都没填": {nil, 1, "emails"}, "一次太多": {many, 1, "emails"}, "0 级": {[]string{"a@example.com"}, 0, "role"}, "没有这一级": {[]string{"a@example.com"}, 4, "role"}} {
		var problem *model.InputProblem
		if _, err := m.AddMembers(ctx, m.ops, c.emails, c.role); !errors.As(err, &problem) || problem.Field != c.field {
			t.Errorf("%s：%v", what, err)
		}
	}
}

// 改邮箱：旧的登录、口令、外部身份、程序都不算数，编号、名字、等级、启停留着；两种登录方式的人都行；邮箱不变也做得了
func TestChangeMemberEmail(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	m.programs.look = func(int64) string { return "" }
	bob := localaccountstest.Member(t, m.db, m.accounts, "bob", memberPassword, 2)
	dana, off := m.social("Dana", 1), m.social("Off", 1)
	if err := m.ChangeUserStatus(ctx, m.ops, off, database.UserStatusDisabled); err != nil {
		t.Fatal(err)
	}
	m.programs.done = nil
	in := map[int64]string{bob: m.signedIn(bob), dana: m.signedIn(dana)}
	for id, email := range map[int64]string{bob: "Bob@New.example", dana: "Dana@example.com", off: "off@new.example"} {
		before := m.get(id)
		if err := m.ChangeMemberEmail(ctx, m.ops, id, email); err != nil {
			t.Fatal(err)
		}
		after := m.get(id)
		if after.Email != strings.ToLower(email) || after.RegisteredAt != nil || after.Kind != database.UserKindLocal || after.Role != before.Role || after.Status != before.Status ||
			after.DisplayName != before.DisplayName || after.Username != before.Username {
			t.Errorf("之前 %+v\n之后 %+v", before, after)
		}
		if left := m.alive(in[id]); len(left) != 0 {
			t.Errorf("旧登录还能用：%v", left)
		}
		if len(m.programs.done) != 2 {
			t.Errorf("清掉登录方式的前后各断一次程序：%v", m.programs.done)
		}
		m.programs.done = nil
	}
	var left int
	if err := m.db.Conn.QueryRow(`SELECT (SELECT COUNT(*) FROM user_identities) + (SELECT COUNT(*) FROM idp_local_passwords)`).Scan(&left); err != nil || left != 1 {
		t.Errorf("只该剩 ops 的口令，还有 %d 样 %v", left, err)
	}
}

// 做不了的说清为什么，什么都不动
func TestChangeMemberEmail_Refused(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	second, bob := m.local("second", database.UserRoleAdmin), m.social("bob", 1)
	m.listed("carol", 1)
	bot := &database.User{Username: "ci-bot", Status: 1}
	if err := m.db.ServiceAccount.Create(ctx, bot); err != nil {
		t.Fatal(err)
	}
	reason := func(err error) model.MemberProtection {
		var protected *model.MemberProtected
		errors.As(err, &protected)
		if protected == nil {
			return ""
		}
		return protected.Reason
	}
	if err := m.ChangeMemberEmail(ctx, m.ops, m.ops.UserID, "me@new.example"); reason(err) != model.ProtectedSelf {
		t.Errorf("对自己：%v", err)
	}
	if err := m.ChangeMemberEmail(ctx, m.ops, second, "second@new.example"); reason(err) != model.ProtectedAdmin {
		t.Errorf("对管理员：%v", err)
	}
	for _, id := range []int64{bot.ID, 999} {
		if err := m.ChangeMemberEmail(ctx, m.ops, id, "x@new.example"); !errors.Is(err, database.ErrUserNotFound) {
			t.Errorf("编号 %d：%v", id, err)
		}
	}
	var problem *model.InputProblem
	if err := m.ChangeMemberEmail(ctx, m.ops, bob, "nope"); !errors.As(err, &problem) || problem.Field != "email" {
		t.Errorf("不是邮箱：%v", err)
	}
	if err := m.ChangeMemberEmail(ctx, m.ops, bob, "CAROL@example.com"); !errors.Is(err, database.ErrEmailTaken) {
		t.Errorf("别人在用：%v", err)
	}
	if u := m.get(bob); u.Email != "bob@example.com" || u.RegisteredAt == nil || u.Kind != database.UserKindSocial {
		t.Errorf("没改成却动了他：%+v", u)
	}
}

// 登录没退出成、程序没断干净：停在那里、照实说，登录方式一样都没动；再做一次就行
func TestChangeMemberEmail_StopsWhenLoginsRemain(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	m.programs.look = func(int64) string { return "" }
	bob := localaccountstest.Member(t, m.db, m.accounts, "bob", memberPassword, 1)
	untouched := func(what string) {
		t.Helper()
		holders, _ := m.db.LocalAccount.PasswordHolders(ctx)
		if u := m.get(bob); u.RegisteredAt == nil || u.Email != "" || !holders[bob] {
			t.Errorf("%s：登录方式被动了：%+v", what, u)
		}
	}
	locked := errors.New("db locked")
	m.kicks.err = locked
	var sessions *model.SessionsKept
	if err := m.ChangeMemberEmail(ctx, m.ops, bob, "bob@new.example"); !errors.As(err, &sessions) {
		t.Errorf("登录没退出成：%v", err)
	}
	untouched("登录没退出成")
	m.kicks.err, m.programs.err = nil, locked
	var programs *model.ProgramsKept
	if err := m.ChangeMemberEmail(ctx, m.ops, bob, "bob@new.example"); !errors.As(err, &programs) {
		t.Errorf("程序没断干净：%v", err)
	}
	untouched("程序没断干净")
	m.programs.err = nil
	if err := m.ChangeMemberEmail(ctx, m.ops, bob, "bob@new.example"); err != nil || m.get(bob).Email != "bob@new.example" {
		t.Errorf("再做一次：%v %+v", err, m.get(bob))
	}
}

// 两步之间恰好又登录进来一次：清登录方式的那个事务把它也作废
func TestChangeMemberEmail_LoginInBetween(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	bob := localaccountstest.Member(t, m.db, m.accounts, "bob", memberPassword, 1)
	var late *session.Tokens
	m.programs.look = func(id int64) string { // 第一次断程序在退出登录之后、清登录方式之前
		if late == nil {
			late, _ = m.sessions.Start(ctx, m.get(id), sessionByPassword)
		}
		return ""
	}
	if err := m.ChangeMemberEmail(ctx, m.ops, bob, "bob@new.example"); err != nil {
		t.Fatal(err)
	}
	if late == nil {
		t.Fatal("没有插进去一次登录，这次不算数")
	}
	if _, err := m.sessions.VerifyAccessToken(ctx, late.AccessToken); !errors.Is(err, session.ErrSessionEnded) {
		t.Errorf("旧密码作废了，旧登录还在：%v", err)
	}
}

// 告诉旧邮箱：改成了才说，说的是原来那个；没有邮箱的没处说，还没注册过的（多半是把写错的邮箱改对）、没配发信的不说
func TestChangeMemberEmail_TellsTheOldAddress(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	told := &memberMail{configured: true}
	m.UserService.mail = told
	bob, old, typo := m.social("bob", 1), m.local("old", 1), m.listed("tpyo", 1)
	if err := m.ChangeMemberEmail(ctx, m.ops, bob, "not an address"); err == nil || len(told.sent) != 0 {
		t.Errorf("没改成：%v %v", err, told.sent)
	}
	for id, email := range map[int64]string{bob: "bob@new.example", old: "old@new.example", typo: "typo@example.com"} {
		if err := m.ChangeMemberEmail(ctx, m.ops, id, email); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(told.sent, []string{"bob@example.com → bob@new.example"}) {
		t.Errorf("%v", told.sent)
	}
	carol := m.social("carol", 1)
	told.configured, told.sent = false, nil
	if err := m.ChangeMemberEmail(ctx, m.ops, carol, "carol@new.example"); err != nil || len(told.sent) != 0 {
		t.Errorf("没配发信：%v %v", err, told.sent)
	}
}

// memberMail 配没配发信由测试定，记下寄给旧邮箱的
type memberMail struct {
	configured bool
	sent       []string
}

func (m *memberMail) Configured(context.Context) (bool, error) { return m.configured, nil }

func (m *memberMail) EmailChanged(_ context.Context, was, now string) {
	m.sent = append(m.sent, was+" → "+now)
}

// 系统退出一个人的全部登录：两样都去做，哪一样没做成都报出来
func TestSignOutEverywhere(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	m.programs.look = func(int64) string { return "" }
	bob := m.social("bob", 1)
	in := m.signedIn(bob)
	m.kicks.err = errors.New("db locked")
	var sessions *model.SessionsKept
	var programs *model.ProgramsKept
	if err := m.SignOutEverywhere(ctx, bob); !errors.As(err, &sessions) || errors.As(err, &programs) || len(m.programs.done) != 1 {
		t.Errorf("登录没退出成时程序照断：%v %v", err, m.programs.done)
	}
	m.kicks.err, m.programs.err = nil, errors.New("db locked")
	if err := m.SignOutEverywhere(ctx, bob); !errors.As(err, &programs) || len(m.alive(in)) != 0 {
		t.Errorf("程序没断干净时登录照退：%v", err)
	}
	m.programs.err = nil
	if err := m.SignOutEverywhere(ctx, bob); err != nil {
		t.Error(err)
	}
}

// redoneRoster 加人的事务做完被数据库退回，从头再做之前别人把 taken 加进了名单
type redoneRoster struct {
	MemberRoster
	taken string
}

var errRedone = errors.New("退回重做")

func (r redoneRoster) InTx(ctx context.Context, do func(on database.Queryer) error) error {
	err := r.MemberRoster.InTx(ctx, func(on database.Queryer) error { return errors.Join(do(on), errRedone) })
	if !errors.Is(err, errRedone) {
		return err
	}
	if err := r.MemberRoster.InTx(ctx, func(on database.Queryer) error {
		_, err := r.MemberRoster.Add(ctx, on, []database.NewMember{{Email: r.taken}})
		return err
	}); err != nil {
		return err
	}
	return r.MemberRoster.InTx(ctx, do)
}

// 每个邮箱加没加上，照最后成的那一次说
func TestAddMembers_RedoneTransaction(t *testing.T) {
	m := newMembers(t)
	m.roster = redoneRoster{m.roster, "bob@example.com"}
	got, err := m.AddMembers(t.Context(), m.ops, []string{"bob@example.com", "carol@example.com"}, 1)
	if err != nil || len(got) != 2 || got[0].Result != model.MemberAlreadyListed || got[1].Result != model.MemberAddedNew {
		t.Errorf("bob 是别人加的、carol 是这次加的，得到 %+v（%v）", got, err)
	}
}
