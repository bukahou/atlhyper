package operations

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/externallogin"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// applicants 批准、名单接真的 SQLite，动手的人与成员同 newMembers
func (m *members) applicants() *ApplicantService {
	return NewApplicantService(m.db.Applicants, m.db.Preapproved, m.db.User, m.db.Audit, NewRecentIdentity(m.sessions, "google"), externallogin.AllowList{})
}

// apply 一个第一次来的人；邮箱是 <名字>@example.com，上游说验证过没有由 verified 定
func (m *members) apply(name string, verified bool) int64 {
	m.t.Helper()
	u := &database.SocialUser{InternalID: "k-" + name, Upstream: "google", SocialProfile: database.SocialProfile{DisplayName: name, Email: name + "@Example.com", EmailVerified: verified}}
	if _, err := m.db.SocialAccount.CreateApplicant(context.Background(), u, &database.SocialIdentity{Issuer: "https://id.example.com", Subject: name}); err != nil {
		m.t.Fatal(err)
	}
	return u.ID
}

// 批准、预先批准成管理员要刚确认过是本人，1、2 级不用；0 级与超出范围的不给。没过时什么都不动
func TestApplicants_GivingAdminNeedsConfirmation(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	s, alice := m.applicants(), m.apply("alice", true)
	stale := m.ops
	stale.AuthenticatedAt = time.Now().Add(-time.Hour)
	gives := map[string]func(by model.Operator, role int) error{
		"批准": func(by model.Operator, role int) error {
			return s.ApproveApplicant(ctx, by, alice, model.ApplicantWaiting, role)
		},
		"预先批准": func(by model.Operator, role int) error {
			_, err := s.PreapproveEmail(ctx, by, "dana@example.com", role)
			return err
		},
	}
	for what, give := range gives {
		var reauth *model.ReauthRequired
		if err := give(stale, 3); !errors.As(err, &reauth) || reauth.Method != model.ReauthPassword {
			t.Errorf("%s成管理员、登录很久了：%v", what, err)
		}
		for _, role := range []int{-1, 0, 4} {
			var problem *model.InputProblem
			if err := give(m.ops, role); !errors.As(err, &problem) || problem.Field != "role" {
				t.Errorf("%s给 %d 级：%v", what, role, err)
			}
		}
	}
	if emails, _ := m.db.Preapproved.List(ctx); len(emails) != 0 || m.get(alice).Status != database.UserStatusWaiting {
		t.Errorf("没过时动了东西：%v %+v", emails, m.get(alice))
	}
	for what, give := range gives {
		if err := give(stale, 2); err != nil {
			t.Errorf("%s给 2 级不用确认：%v", what, err)
		}
	}
	if u := m.get(alice); u.Status != database.UserStatusActive || u.Role != 2 {
		t.Errorf("%+v", u)
	}
	if err := s.ApproveApplicant(ctx, m.ops, m.apply("bob", true), model.ApplicantWaiting, 3); err != nil {
		t.Errorf("刚确认过的能给管理员：%v", err)
	}
}

// 批准与拒绝同时点：只成一个，另一个说已经变了；库里就是成的那一个
func TestApplicants_ApproveAndRejectAtOnce(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	s := m.applicants()
	won := map[int]int{}
	for i := range 40 {
		id := m.apply(fmt.Sprintf("user-%d", i), true)
		var approveErr, rejectErr error
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() { <-start; approveErr = s.ApproveApplicant(ctx, m.ops, id, model.ApplicantWaiting, 1) })
		wg.Go(func() { <-start; rejectErr = s.RejectApplicant(ctx, id) })
		close(start)
		wg.Wait()
		status := m.get(id).Status
		won[status]++
		approved := approveErr == nil && errors.Is(rejectErr, database.ErrApplicantChanged) && status == database.UserStatusActive
		rejected := rejectErr == nil && errors.Is(approveErr, database.ErrApplicantChanged) && status == database.UserStatusRejected
		if !approved && !rejected {
			t.Fatalf("第 %d 轮：批准 %v、拒绝 %v、状态 %d", i, approveErr, rejectErr, status)
		}
	}
	t.Logf("批准成 %d 次，拒绝成 %d 次", won[database.UserStatusActive], won[database.UserStatusRejected])
}

// 拒绝、删除、批准只对那一步的人管用：成员、别的种类、没有的编号都碰不到
func TestApplicants_OnlyTouchApplicants(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	s := m.applicants()
	dana, bob := m.social("Dana", 2), m.local("bob", 1)
	bot := &database.User{Username: "ci-bot", Status: 1}
	if err := m.db.ServiceAccount.Create(ctx, bot); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]int64{"外部账号的成员": dana, "本地账号": bob, "服务账号": bot.ID, "自己": m.ops.UserID, "没有的编号": 999} {
		for what, err := range map[string]error{
			"批准":      s.ApproveApplicant(ctx, m.ops, id, model.ApplicantWaiting, 3),
			"把没通过的批准": s.ApproveApplicant(ctx, m.ops, id, model.ApplicantRejected, 3),
			"拒绝":      s.RejectApplicant(ctx, id), "删除": s.DeleteApplicant(ctx, id),
		} {
			if !errors.Is(err, database.ErrApplicantChanged) {
				t.Errorf("%s · %s：%v", name, what, err)
			}
		}
	}
	if u := m.get(dana); u.Status != 1 || u.Role != 2 {
		t.Errorf("%+v", u)
	}
}

// 加进名单：对库里已有的人意味着什么说得清；对他不起作用的不加
func TestApplicants_PreapproveSaysWhatItMeans(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	s := m.applicants()
	member := m.apply("member", true)
	if err := s.ApproveApplicant(ctx, m.ops, member, model.ApplicantWaiting, 1); err != nil {
		t.Fatal(err)
	}
	m.apply("waiting", true)
	m.apply("unverified", false)
	if err := s.RejectApplicant(ctx, m.apply("rejected", true)); err != nil {
		t.Fatal(err)
	}
	if err := m.db.LocalAccount.Create(ctx, &database.User{Username: "bob", Email: "Bob@example.com", Role: 1, Status: 1}); err != nil {
		t.Fatal(err)
	}
	for email, want := range map[string]model.PreapprovalAdded{
		" New@Example.com ":      {Effect: model.PreapprovalForNewcomer},
		"WAITING@example.com":    {Effect: model.PreapprovalForWaiting, Name: "waiting (google)"},
		"unverified@example.com": {Effect: model.PreapprovalUnverified, Name: "unverified (google)"},
		"bob@example.com":        {Effect: model.PreapprovalLocalMember, Name: "bob"},
	} {
		if added, err := s.PreapproveEmail(ctx, m.ops, email, 1); err != nil || *added != want {
			t.Errorf("%s：%+v %v，want %+v", email, added, err, want)
		}
	}
	for email, want := range map[string]model.PreapprovalRefused{
		"new@example.com":      {Reason: model.PreapprovalListed},
		"member@example.com":   {Reason: model.PreapprovalMember, Name: "member (google)"},
		"rejected@example.com": {Reason: model.PreapprovalRejected, Name: "rejected (google)"},
	} {
		var refused *model.PreapprovalRefused
		if _, err := s.PreapproveEmail(ctx, m.ops, email, 1); !errors.As(err, &refused) || *refused != want {
			t.Errorf("%s：%v，want %+v", email, err, want)
		}
	}
	for _, email := range []string{"", "nobody", "a b@example.com", "Alice <alice@example.com>", "a@example.com, b@example.com"} {
		var problem *model.InputProblem
		if _, err := s.PreapproveEmail(ctx, m.ops, email, 1); !errors.As(err, &problem) || problem.Field != "email" {
			t.Errorf("%q：%v", email, err)
		}
	}
	emails, err := m.db.Preapproved.List(ctx)
	if err != nil || len(emails) != 4 {
		t.Fatalf("%d 条 %v", len(emails), err)
	}
	for _, e := range emails {
		if e.AddedBy != "ops" || e.AddedByID != m.ops.UserID || e.CreatedAt.IsZero() || e.Email != database.NormalizeEmail(e.Email) {
			t.Errorf("%+v", e)
		}
	}
	if err := errors.Join(s.RemovePreapproval(ctx, "NEW@example.com"), s.RemovePreapproval(ctx, "bob@example.com")); err != nil {
		t.Error(err)
	}
	if err := s.RemovePreapproval(ctx, "new@example.com"); !errors.Is(err, database.ErrEmailNotPreapproved) {
		t.Errorf("已经去掉的再去一次：%v", err)
	}
	if emails, _ := m.db.Preapproved.List(ctx); len(emails) != 2 {
		t.Errorf("剩 %d 条", len(emails))
	}
}

// 配置限制了谁能来申请、而这个邮箱不在里面：照加，说清楚他进不来；已经在等批准的人不再问那份配置，不这样说
func TestApplicants_PreapproveOutsideTheAllowList(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	m.apply("waiting", true)
	if err := m.db.LocalAccount.Create(ctx, &database.User{Username: "bob", Email: "bob@example.com", Role: 1, Status: 1}); err != nil {
		t.Fatal(err)
	}
	s := NewApplicantService(m.db.Applicants, m.db.Preapproved, m.db.User, m.db.Audit, NewRecentIdentity(m.sessions, "google"),
		externallogin.AllowList{Emails: []string{"dana@example.com"}, Domains: []string{"example.org"}})
	for email, want := range map[string]model.PreapprovalAdded{
		"new@example.com":     {Effect: model.PreapprovalForNewcomer, OutsideAllowList: true},
		"bob@example.com":     {Effect: model.PreapprovalLocalMember, Name: "bob", OutsideAllowList: true},
		"waiting@example.com": {Effect: model.PreapprovalForWaiting, Name: "waiting (google)"},
		" Dana@Example.com":   {Effect: model.PreapprovalForNewcomer},
		"new@Example.org":     {Effect: model.PreapprovalForNewcomer},
		"new@sub.example.org": {Effect: model.PreapprovalForNewcomer, OutsideAllowList: true},
	} {
		if added, err := s.PreapproveEmail(ctx, m.ops, email, 1); err != nil || *added != want {
			t.Errorf("%s：%+v %v，want %+v", email, added, err, want)
		}
	}
	if emails, _ := m.db.Preapproved.List(ctx); len(emails) != 6 {
		t.Errorf("都要加进去，得到 %d 条", len(emails))
	}
}

// 清掉过期的：审计写不成也照样清，另记日志；清掉几个就说几个
func TestApplicants_ExpireSurvivesAuditFailure(t *testing.T) {
	m, ctx := newMembers(t), context.Background()
	m.apply("old", true)
	s := NewApplicantService(m.db.Applicants, m.db.Preapproved, m.db.User, brokenAudit{}, NewRecentIdentity(m.sessions, "google"), externallogin.AllowList{})
	if n, err := s.ExpireApplications(ctx, time.Now().Add(time.Minute)); err != nil || n != 1 {
		t.Errorf("%d %v", n, err)
	}
	if left, _ := m.db.Applicants.List(ctx); len(left) != 0 {
		t.Errorf("还剩 %d 个", len(left))
	}
}

type brokenAudit struct{}

func (brokenAudit) Create(context.Context, *database.AuditLog) error { return errors.New("disk full") }
