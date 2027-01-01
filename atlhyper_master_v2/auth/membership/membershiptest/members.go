// Package membershiptest 测试里往成员名单上放人：走真的路（加进名单、占住那一行）
package membershiptest

import (
	"cmp"
	"context"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/membership"
)

// Listed 加一个还没注册的人，返回编号
func Listed(t testing.TB, db *database.DB, email string, role int) int64 {
	t.Helper()
	id, err := db.Members.Add(context.Background(), db.Conn, database.NewMember{Email: email, Role: role, AddedByID: 1, AddedBy: "ops"})
	if err != nil || id == 0 {
		t.Fatalf("把 %s 加进名单：%d %v", email, id, err)
	}
	return id
}

// ExternalMember 一个用外部账号注册过的人；没写的取默认：issuer 是 https://id.example.com，上游名是 google，
// 名单上的邮箱是 <Subject>@example.com，上游给的邮箱与名单上的一样
type ExternalMember struct {
	Issuer, Subject, Upstream string
	Name                      string
	Email, UpstreamEmail      string
	Role                      int
}

// External 加进名单、第一次用外部账号登录，返回编号
func External(t testing.TB, db *database.DB, who ExternalMember) int64 {
	t.Helper()
	email := cmp.Or(who.Email, who.Subject+"@example.com")
	Listed(t, db, email, who.Role)
	user := &database.SocialUser{InternalID: "key-" + who.Upstream + who.Subject, Upstream: cmp.Or(who.Upstream, "google"),
		SocialProfile: database.SocialProfile{DisplayName: who.Name, Email: cmp.Or(who.UpstreamEmail, email), EmailVerified: true}}
	identity := &database.SocialIdentity{Issuer: cmp.Or(who.Issuer, "https://id.example.com"), Subject: who.Subject, Email: user.Email}
	roster := membership.NewMembership(db.Members)
	if err := roster.InTx(context.Background(), func(on database.Queryer) error {
		return roster.RegisterExternal(context.Background(), on, email, user, identity)
	}); err != nil {
		t.Fatalf("%s 用外部账号注册：%v", email, err)
	}
	return user.ID
}
