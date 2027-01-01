package repo_test

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

// 改自己账号的几条写都带着条件：用外部账号登录的、已经有邮箱的、名单上的邮箱已经换了的、停用着的，都不动
func TestLocalAccount_ConditionalWrites(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	social := createSocial(t, db, "Alice", "alice")
	bob := &database.User{Username: "bob", Status: database.UserStatusActive}
	carol := &database.User{Username: "carol", Status: database.UserStatusActive}
	if err := errors.Join(db.LocalAccount.Create(ctx, bob), db.LocalAccount.Create(ctx, carol)); err != nil {
		t.Fatal(err)
	}
	get := func(id int64) *database.User {
		u, err := db.User.GetByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}

	if err := db.LocalAccount.AddEmail(ctx, bob.ID, "Alice@example.com"); !errors.Is(err, database.ErrEmailTaken) {
		t.Errorf("名单里别人的：%v", err)
	}
	if err := db.LocalAccount.AddEmail(ctx, bob.ID, "Bob@Example.com"); err != nil {
		t.Fatal(err)
	}
	if u := get(bob.ID); u.Email != "bob@example.com" || !u.EmailVerified {
		t.Errorf("%+v", u)
	}
	for what, id := range map[string]int64{"已经有了": bob.ID, "用外部账号登录的": social.ID} {
		if err := db.LocalAccount.AddEmail(ctx, id, "other@example.com"); !errors.Is(err, database.ErrUserNotFound) || get(id).Email == "other@example.com" {
			t.Errorf("%s：%v %+v", what, err, get(id))
		}
	}

	if err := db.LocalAccount.SetEmail(ctx, carol.ID, "n/a", false); err != nil { // 有了，但没证明过：补的那个换掉它
		t.Fatal(err)
	}
	if err := db.LocalAccount.AddEmail(ctx, carol.ID, "carol@example.com"); err != nil || get(carol.ID).Email != "carol@example.com" || !get(carol.ID).EmailVerified {
		t.Errorf("没证明过的：%v %+v", err, get(carol.ID))
	}

	if err := db.LocalAccount.SetEmail(ctx, bob.ID, "bob@new.example", false); err != nil {
		t.Fatal(err)
	}
	for email, want := range map[string]bool{"bob@example.com": false, "BOB@new.example": true} {
		if ok, err := db.LocalAccount.UseEmailToSignIn(ctx, bob.ID, email); ok != want || err != nil || get(bob.ID).EmailVerified != want {
			t.Errorf("%s：%v %v %+v", email, ok, err, get(bob.ID))
		}
		if err := db.LocalAccount.SetEmail(ctx, bob.ID, "bob@new.example", false); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.LocalAccount.Disable(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.LocalAccount.UseEmailToSignIn(ctx, bob.ID, "bob@new.example"); ok || err != nil {
		t.Errorf("停用着的：%v %v", ok, err)
	}

	if err := db.LocalAccount.SetDisplayName(ctx, carol.ID, "Carol"); err != nil || get(carol.ID).DisplayName != "Carol" {
		t.Errorf("%v %+v", err, get(carol.ID))
	}
	for _, name := range []string{"BOB", "alice"} { // 别人的账号名、别人的名字
		if err := db.LocalAccount.SetDisplayName(ctx, carol.ID, name); !errors.Is(err, database.ErrNameTaken) || get(carol.ID).DisplayName != "Carol" {
			t.Errorf("%s：%v %+v", name, err, get(carol.ID))
		}
	}
	for _, name := range []string{"carol", "CAROL"} { // 自己的账号名、只改大小写
		if err := db.LocalAccount.SetDisplayName(ctx, carol.ID, name); err != nil {
			t.Errorf("%s：%v", name, err)
		}
	}
	if err := db.LocalAccount.SetDisplayName(ctx, 999, "nobody"); !errors.Is(err, database.ErrUserNotFound) {
		t.Errorf("没有这个人：%v", err)
	}
	if err := db.LocalAccount.SetDisplayName(ctx, social.ID, "Mallory"); !errors.Is(err, database.ErrUserNotFound) || get(social.ID).DisplayName != "Alice" {
		t.Errorf("外部账号的名字以那边的为准：%v %+v", err, get(social.ID))
	}
}
