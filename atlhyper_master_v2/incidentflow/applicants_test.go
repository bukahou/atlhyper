package incidentflow

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
)

// 还没批准的、没有通过的人不在处理人的名单里，也转交不给他；等级那一列写着什么都一样
func TestApplicantsAreNotAssignable(t *testing.T) {
	s, db := setup(t)
	ctx := context.Background()
	alice := userID(t, db, "alice")
	before, err := s.Assignable(ctx, 0)
	if err != nil || len(before) == 0 {
		t.Fatalf("%v %v", before, err)
	}
	for _, status := range []int{database.UserStatusWaiting, database.UserStatusRejected} {
		u := &database.SocialUser{InternalID: "k", Status: status, Role: 3, Upstream: "google", SocialProfile: database.SocialProfile{DisplayName: "Mallory"}}
		if err := db.SocialAccount.CreateWithIdentity(ctx, u, &database.SocialIdentity{Issuer: "https://id.example.com", Subject: "mallory"}); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Assignable(ctx, 0); err != nil || len(got) != len(before) {
			t.Errorf("状态 %d 的人进了处理人名单：%v %v", status, got, err)
		}
		if _, err := s.Handoff(ctx, "inc-live", alice, u.ID, "", seenNow(t, db, "inc-live")); !errors.Is(err, ErrTargetNotAllowed) {
			t.Errorf("转交给状态 %d 的人：%v", status, err)
		}
		if _, err := db.Conn.Exec(`DELETE FROM user_identities; DELETE FROM users WHERE id = ?`, u.ID); err != nil {
			t.Fatal(err)
		}
	}
}
