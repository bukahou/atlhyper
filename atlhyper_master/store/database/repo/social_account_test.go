package repo_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
	"AtlHyper/atlhyper_master/store/database/repo"
)

// 真实 SQLite（临时文件 + 全量迁移），验证的是 SQL 与约束本身
func openTestDB(t *testing.T) *database.DB {
	t.Helper()
	db := databasetest.Open(t)
	repo.Init(db, db.Engine.Dialect())
	return db
}

const testIssuer = "https://issuer.example.com"

// createSocial 一个用外部账号注册过的人，0 级；名单上的邮箱是 <subject>@example.com
func createSocial(t *testing.T, db *database.DB, name, subject string) *database.User {
	t.Helper()
	ctx := context.Background()
	email := subject + "@example.com"
	if id, err := db.Members.Add(ctx, db.Conn, database.NewMember{Email: email}); err != nil || id == 0 {
		t.Fatalf("加进名单 %s: %v", subject, err)
	}
	u := &database.SocialUser{InternalID: "key-" + subject, Upstream: "example", SocialProfile: database.SocialProfile{DisplayName: name, Email: email}}
	if err := db.Members.InTx(ctx, func(on database.Queryer) error {
		claimed, err := db.Members.ClaimExternal(ctx, on, email, u, &database.SocialIdentity{Issuer: testIssuer, Subject: subject})
		if err == nil && !claimed {
			err = errors.New("没占到")
		}
		return err
	}); err != nil {
		t.Fatalf("建第三方账号 %s: %v", subject, err)
	}
	got, err := db.User.GetByID(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// 签发方与编号逐字节比较；两个没有用户名的不相撞
func TestSocialAccount_FindIdentity(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	u := createSocial(t, db, "Alice", "sub-1")
	createSocial(t, db, "Bob", "sub-2")

	id, found, err := db.UserIdentity.FindUserID(ctx, testIssuer, "sub-1")
	if err != nil || !found || id != u.ID {
		t.Errorf("FindUserID = %d, %v, %v；want %d", id, found, err, u.ID)
	}
	for _, other := range [][2]string{{"https://other.example.com", "sub-1"}, {testIssuer + "/", "sub-1"}, {testIssuer, "SUB-1"}} {
		if identity, err := db.SocialAccount.FindIdentity(ctx, other[0], other[1]); identity != nil || err != nil {
			t.Errorf("%v 是另一个身份：%+v %v", other, identity, err)
		}
	}
	if u.Kind != database.UserKindSocial || u.Role != 0 || u.Username != "" || u.Upstream != "example" {
		t.Errorf("建出来的账号 %+v", u)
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

// 本地账号的仓库只看得见本地账号：第三方账号即使有用户名（以前建的）也找不到
func TestLocalAccount_SeesOnlyLocal(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	createHuman(t, db, "local")
	createServiceAccount(t, db, "chatbot", 1)
	if _, err := db.Conn.Exec(`UPDATE users SET username = 'ext' WHERE id = ?`, createSocial(t, db, "Ext", "sub-1").ID); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"local": true, "ext": false, "chatbot": false, "": false} {
		if got, err := db.LocalAccount.GetByUsername(ctx, name); err != nil || (got != nil) != want {
			t.Errorf("%q：%+v %v，应查到 = %v", name, got, err, want)
		}
	}
}

// 删掉第三方账号时外部身份同一个事务里删：之后同一个身份是一个新的 0 级账号；删账号没成时身份也还在
func TestUserDelete_RemovesIdentitiesTogether(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	u, other := createSocial(t, db, "Alice", "sub-1"), createSocial(t, db, "Bob", "sub-2")
	if err := db.User.ChangeRole(ctx, u.ID, 2); err != nil {
		t.Fatal(err)
	}

	// 另有一张表指着他：外部身份删掉之后，删账号的那一句被外键挡下（外键几种数据库都有，触发器各写各的）
	for _, statement := range []string{
		`CREATE TABLE block_delete (user_id BIGINT, FOREIGN KEY (user_id) REFERENCES users(id))`,
		fmt.Sprintf(`INSERT INTO block_delete (user_id) VALUES (%d)`, u.ID),
	} {
		if _, err := db.Conn.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.User.Delete(ctx, u.ID); err == nil || !strings.Contains(strings.ToLower(err.Error()), "foreign key") {
		t.Fatalf("删账号应失败：%v", err)
	}
	if identity, _ := db.SocialAccount.FindIdentity(ctx, testIssuer, "sub-1"); identity == nil {
		t.Error("账号没删成，外部身份却没了：这个人再登录会另建一个号")
	}
	if _, err := db.Conn.Exec(`DROP TABLE block_delete`); err != nil {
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
