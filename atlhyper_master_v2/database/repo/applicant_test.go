package repo_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// createApplicant 一个等批准的人；邮箱是 <编号>@example.com，上游说验证过
func createApplicant(t *testing.T, db *database.DB, subject string) *database.SocialUser {
	t.Helper()
	u := &database.SocialUser{InternalID: "key-" + subject, Upstream: "example", SocialProfile: database.SocialProfile{DisplayName: subject, Email: subject + "@example.com", EmailVerified: true}}
	if _, err := db.SocialAccount.CreateApplicant(context.Background(), u, &database.SocialIdentity{Issuer: testIssuer, Subject: subject}); err != nil {
		t.Fatal(err)
	}
	return u
}

// 改库的语句自己守着：给成员用的改等级、启停、删除都改不到还没批准的人，也不在成员的列表里
func TestApplicant_MemberWritesDoNotReachThem(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	waiting, rejected := createApplicant(t, db, "waiting"), createApplicant(t, db, "rejected")
	if err := db.Applicants.Reject(ctx, rejected.ID); err != nil {
		t.Fatal(err)
	}
	for id, status := range map[int64]int{waiting.ID: database.UserStatusWaiting, rejected.ID: database.UserStatusRejected} {
		for what, err := range map[string]error{
			"启用": db.User.ChangeStatus(ctx, id, database.UserStatusActive), "停用": db.User.ChangeStatus(ctx, id, database.UserStatusDisabled),
			"改等级": db.User.ChangeRole(ctx, id, 2), "改成管理员": db.User.ChangeRole(ctx, id, 3), "删除": db.User.Delete(ctx, id),
		} {
			if !errors.Is(err, database.ErrNotAMember) {
				t.Errorf("状态 %d 的人，%s：%v", status, what, err)
			}
		}
		if u, err := db.User.GetByID(ctx, id); err != nil || u == nil || u.Status != status || u.Role != 0 {
			t.Errorf("动了他：%+v %v", u, err)
		}
	}
	if people, err := db.User.ListPeople(ctx); err != nil || len(people) != 0 {
		t.Errorf("成员列表里有他们：%d 个 %v", len(people), err)
	}
}

// 名单只放在等的人进来；他已经不在等了，名单里的那一条留着
func TestApplicant_PreapprovalIsKeptWhenNotUsed(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	u := createApplicant(t, db, "alice")
	if err := db.Preapproved.Add(ctx, &database.PreapprovedEmail{Email: "Alice@Example.com", Role: 2, AddedBy: "ops"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Applicants.Reject(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if used, err := db.Applicants.UsePreapproval(ctx, u.ID, "alice@example.com"); used != nil || err != nil {
		t.Errorf("没通过的人凭名单进来了：%+v %v", used, err)
	}
	if left, _ := db.Preapproved.List(ctx); len(left) != 1 {
		t.Errorf("没用上的那一条不见了：%d 条", len(left))
	}
	if used, err := db.Applicants.UsePreapproval(ctx, createApplicant(t, db, "bob").ID, "ALICE@example.com"); err != nil || used == nil || used.Role != 2 || used.AddedBy != "ops" {
		t.Errorf("在等的人：%+v %v", used, err)
	}
}

// 又来一次只记时刻；成员不记
func TestApplicant_RecordAttempt(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	u, member := createApplicant(t, db, "alice"), createSocial(t, db, "Bob", "bob")
	if _, err := db.Conn.Exec(`UPDATE users SET created_at = '2026-12-01T00:00:00Z', last_attempt_at = CASE WHEN id = ? THEN '2026-12-02T00:00:00Z' END`, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(db.Applicants.RecordAttempt(ctx, u.ID), db.Applicants.RecordAttempt(ctx, member.ID)); err != nil {
		t.Fatal(err)
	}
	list, err := db.Applicants.List(ctx)
	if err != nil || len(list) != 1 || time.Since(list[0].LastAttemptAt) > time.Minute || list[0].CreatedAt.Format(time.DateOnly) != "2026-12-01" {
		t.Errorf("%+v %v", list, err)
	}
	var recorded int
	if err := db.Conn.QueryRow(`SELECT COUNT(*) FROM users WHERE last_attempt_at IS NOT NULL`).Scan(&recorded); err != nil || recorded != 1 {
		t.Errorf("成员也记了：%d %v", recorded, err)
	}
}
