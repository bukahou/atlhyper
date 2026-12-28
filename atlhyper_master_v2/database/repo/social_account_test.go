package repo_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
)

// 真实 SQLite（临时文件 + 全量迁移），验证的是 SQL 与约束本身
func openTestDB(t *testing.T) *database.DB {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db
}

const testIssuer = "https://issuer.example.com"

// createSocial 建一个第三方账号（稳定键按编号造，各不相同）
func createSocial(t *testing.T, db *database.DB, name, subject string) *database.SocialUser {
	t.Helper()
	u := socialUser(name, "key-"+subject)
	if err := db.SocialAccount.CreateWithIdentity(context.Background(), u, &database.SocialIdentity{Issuer: testIssuer, Subject: subject}); err != nil {
		t.Fatalf("建第三方账号 %s: %v", subject, err)
	}
	return u
}

func socialUser(name, internalID string) *database.SocialUser {
	return &database.SocialUser{InternalID: internalID, Status: database.UserStatusActive, Upstream: "example", SocialProfile: database.SocialProfile{DisplayName: name}}
}

// 建出来的是 0 级、没有用户名的第三方账号；签发方与编号逐字节比较
func TestSocialAccount_CreateAndFind(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	u := createSocial(t, db, "Alice", "sub-1")
	createSocial(t, db, "Bob", "sub-2") // 第二个没有用户名的，不相撞

	id, found, err := db.UserIdentity.FindUserID(ctx, testIssuer, "sub-1")
	if err != nil || !found || id != u.ID {
		t.Errorf("FindUserID = %d, %v, %v；want %d", id, found, err, u.ID)
	}
	for _, other := range [][2]string{{"https://other.example.com", "sub-1"}, {testIssuer + "/", "sub-1"}, {testIssuer, "SUB-1"}} {
		if identity, err := db.SocialAccount.FindIdentity(ctx, other[0], other[1]); identity != nil || err != nil {
			t.Errorf("%v 是另一个身份：%+v %v", other, identity, err)
		}
	}
	got, err := db.User.GetByID(ctx, u.ID)
	if err != nil || got == nil || got.Kind != database.UserKindSocial || got.Role != 0 || got.Username != "" || got.PasswordHash != "" || got.Upstream != "example" {
		t.Errorf("建出来的账号 %+v %v", got, err)
	}
}

// 撞了哪一样各有各的错误；失败时两行都不留
func TestSocialAccount_CreateConflicts(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	createSocial(t, db, "Alice", "sub-1")
	createHuman(t, db, "alice")

	named := socialUser("Mallory", "key-x")
	named.Username = "alice"
	for label, c := range map[string]struct {
		user    *database.SocialUser
		subject string
		want    error
	}{
		"稳定键":  {socialUser("x", "key-sub-1"), "sub-9", database.ErrInternalIDTaken},
		"外部身份": {socialUser("x", "key-y"), "sub-1", database.ErrIdentityExists},
		"用户名":  {named, "sub-8", database.ErrUsernameTaken},
	} {
		err := db.SocialAccount.CreateWithIdentity(ctx, c.user, &database.SocialIdentity{Issuer: testIssuer, Subject: c.subject})
		if !errors.Is(err, c.want) {
			t.Errorf("撞%s：%v，want %v", label, err, c.want)
		}
	}
	people, err := db.User.ListPeople(ctx)
	if err != nil || len(people) != 2 {
		t.Errorf("失败的建号留下了账号：%d 个 %v", len(people), err)
	}
	for _, subject := range []string{"sub-9", "sub-8"} {
		if identity, _ := db.SocialAccount.FindIdentity(ctx, testIssuer, subject); identity != nil {
			t.Errorf("失败的建号留下了外部身份 %s", subject)
		}
	}
}

// 同一个外部身份几个请求一起第一次登录：只建出一个账号，其余的都说身份（或它的稳定键）已经在了
func TestSocialAccount_ConcurrentFirstSignIn(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	const callers = 8
	errs := make([]error, callers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range callers {
		wg.Go(func() {
			<-start
			errs[i] = db.SocialAccount.CreateWithIdentity(ctx, socialUser("Alice", "key-same"), &database.SocialIdentity{Issuer: testIssuer, Subject: "sub-same"})
		})
	}
	close(start)
	wg.Wait()
	created := 0
	for _, err := range errs {
		switch {
		case err == nil:
			created++
		case !errors.Is(err, database.ErrInternalIDTaken) && !errors.Is(err, database.ErrIdentityExists):
			t.Errorf("没建成的应说清撞了什么：%v", err)
		}
	}
	if people, _ := db.User.ListPeople(ctx); created != 1 || len(people) != 1 {
		t.Errorf("建成 %d 次、留下 %d 个账号，期望各 1", created, len(people))
	}
}

// 第三方账号的读写看不见本地账号与服务账号；用户名查重看全部
func TestSocialAccount_OnlySeesItsOwnKind(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	human, bot := createHuman(t, db, "alice"), createServiceAccount(t, db, "chatbot", 1)
	for _, id := range []int64{human.ID, bot.ID, 404} {
		if u, err := db.SocialAccount.GetByID(ctx, id); u != nil || err != nil {
			t.Errorf("编号 %d：%+v %v", id, u, err)
		}
		if err := errors.Join(db.SocialAccount.UpdateProfile(ctx, id, database.SocialProfile{DisplayName: "Mallory"}), db.SocialAccount.RecordSignIn(ctx, id, "example", "203.0.113.9")); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []int64{human.ID, bot.ID} {
		if u, _ := db.User.GetByID(ctx, id); u.DisplayName == "Mallory" || u.Upstream != "" || u.LastLoginAt != nil {
			t.Errorf("别的种类被改了：%+v", u)
		}
	}
	for name, want := range map[string]bool{"alice": true, "chatbot": true, "nobody": false} {
		if taken, err := db.SocialAccount.UsernameTaken(ctx, name); err != nil || taken != want {
			t.Errorf("用户名 %s 占用 = %v %v，want %v", name, taken, err, want)
		}
	}
}

// 密码登录只看得见本地账号：第三方账号即使有用户名（以前建的）、连口令哈希都被写进了库，也登不进
func TestUser_PasswordLoginSeesOnlyLocal(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	createHuman(t, db, "local")
	createServiceAccount(t, db, "chatbot", 1)
	u := socialUser("Ext", "key-1")
	u.Username = "ext"
	if err := db.SocialAccount.CreateWithIdentity(ctx, u, &database.SocialIdentity{Issuer: testIssuer, Subject: "sub-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Conn.Exec(`UPDATE users SET password_hash = 'hash'`); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"local": true, "ext": false, "chatbot": false, "": false} {
		if got, err := db.User.GetByUsernameForPasswordLogin(ctx, name); err != nil || (got != nil) != want {
			t.Errorf("%q：%+v %v，应查到 = %v", name, got, err, want)
		}
	}
}

// 删掉第三方账号时外部身份同一个事务里删：之后同一个身份是一个新的 0 级账号；删账号没成时身份也还在
func TestUserDelete_RemovesIdentitiesTogether(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	u, other := createSocial(t, db, "Alice", "sub-1"), createSocial(t, db, "Bob", "sub-2")
	if err := db.User.Update(ctx, &database.User{ID: u.ID, DisplayName: "Alice", Role: 3, Status: 1}); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Conn.Exec(`CREATE TRIGGER block_delete BEFORE DELETE ON users BEGIN SELECT RAISE(ABORT, 'blocked'); END`); err != nil {
		t.Fatal(err)
	}
	if err := db.User.Delete(ctx, u.ID); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("删账号应失败：%v", err)
	}
	if identity, _ := db.SocialAccount.FindIdentity(ctx, testIssuer, "sub-1"); identity == nil {
		t.Error("账号没删成，外部身份却没了：这个人再登录会另建一个号")
	}
	if _, err := db.Conn.Exec(`DROP TRIGGER block_delete`); err != nil {
		t.Fatal(err)
	}

	if err := db.User.Delete(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if identity, _ := db.SocialAccount.FindIdentity(ctx, testIssuer, "sub-1"); identity != nil {
		t.Error("账号删了，外部身份还在")
	}
	if identity, _ := db.SocialAccount.FindIdentity(ctx, testIssuer, "sub-2"); identity == nil || identity.UserID != other.ID {
		t.Error("别人的外部身份不应动")
	}
	again := createSocial(t, db, "Alice", "sub-1")
	if got, _ := db.User.GetByID(ctx, again.ID); again.ID == u.ID || got.Role != 0 {
		t.Errorf("再登录应是新的 0 级账号：旧 %d 新 %+v", u.ID, got)
	}
}
