package incidentflow

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
)

// 加进名单、还没注册的人不在处理人的名单里，也转交不给他，等级写着什么都一样；注册之后就行
func TestUnregisteredAreNotAssignable(t *testing.T) {
	s, db := setup(t)
	ctx := context.Background()
	alice := userID(t, db, "alice")
	before, err := s.Assignable(ctx, 0)
	if err != nil || len(before) == 0 {
		t.Fatalf("%v %v", before, err)
	}
	mallory := membershiptest.Listed(t, db, "mallory@example.com", 3)
	if got, err := s.Assignable(ctx, 0); err != nil || len(got) != len(before) {
		t.Errorf("还没注册的人进了处理人名单：%v %v", got, err)
	}
	if _, err := s.Handoff(ctx, "inc-live", alice, mallory, "", seenNow(t, db, "inc-live")); !errors.Is(err, ErrTargetNotAllowed) {
		t.Errorf("转交给还没注册的人：%v", err)
	}
	carol := membershiptest.External(t, db, membershiptest.ExternalMember{Subject: "carol", Name: "Carol", Role: 3})
	if got, err := s.Assignable(ctx, 0); err != nil || len(got) != len(before)+1 {
		t.Errorf("注册过的应当在名单里：%v %v", got, err)
	}
	if owner, err := s.Handoff(ctx, "inc-live", alice, carol, "", seenNow(t, db, "inc-live")); err != nil || owner.Name != "Carol (google)" {
		t.Errorf("转交给注册过的：%+v %v", owner, err)
	}
}
