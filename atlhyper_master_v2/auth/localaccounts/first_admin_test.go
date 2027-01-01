package localaccounts

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/common/logger/loggertest"
)

const adminPassword = "placeholder-admin-pass"

// 新装：建出来、直接能登（不要求先改口令），等级 3；再启动一次什么都不做
func TestFirstAdmin_CreatedOnce(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	admin := FirstAdmin{Username: "ops-admin", Password: adminPassword, DisplayName: "Ops"}
	if err := r.EnsureFirstAdmin(ctx, admin, r.db.User); err != nil {
		t.Fatal(err)
	}
	in := r.signIn("ops-admin", adminPassword, Client{})
	if in.Tokens.User.Role != database.UserRoleAdmin || in.Tokens.User.DisplayName != "Ops" {
		t.Errorf("%+v", in.Tokens.User)
	}
	if err := r.EnsureFirstAdmin(ctx, FirstAdmin{Username: "ops-admin", Password: "x"}, r.db.User); err != nil {
		t.Errorf("已经有了，配置里的口令合不合规则都不影响启动：%v", err)
	}
	r.signIn("ops-admin", adminPassword, Client{})
	if people, _ := r.db.User.ListPeople(ctx); len(people) != 1 {
		t.Errorf("建了 %d 个", len(people))
	}
}

// ⛔ 已有的安装不能起不来：名字不合现在的规则、停用了、被收回过口令、名字被别的种类占着，都什么也不做
func TestFirstAdmin_ExistingIsLeftAlone(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	old := &database.User{Username: "Ops@Example.com", Role: 3, Status: 0}
	if err := r.db.LocalAccount.Create(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := r.db.ServiceAccount.Create(ctx, &database.User{Username: "ci-bot", Status: 1}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Ops@Example.com", "ci-bot"} {
		if err := r.EnsureFirstAdmin(ctx, FirstAdmin{Username: name, Password: "x"}, r.db.User); err != nil {
			t.Errorf("%s：%v", name, err)
		}
	}
	if got, _ := r.db.User.GetByID(ctx, old.ID); got.Status != 0 || got.Username != "Ops@Example.com" {
		t.Errorf("动了已有的：%+v", got)
	}
	if holders, _ := r.db.LocalAccount.PasswordHolders(ctx); len(holders) != 0 {
		t.Errorf("没有口令的不该被配置里的初始口令补上：%v", holders)
	}
}

// 已经有别的进得来的管理员：不再按配置建。最初的那个删掉了，重启之后不会带着配置里的初始口令回来；配置里换一个名字也不会多出一个。
// 只剩还没设过密码的管理员时照样建：不然没有人进得来
func TestFirstAdmin_NotWhenSomeoneElseIsAdmin(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	configured := FirstAdmin{Username: "ops-admin", Password: adminPassword}
	if err := r.EnsureFirstAdmin(ctx, configured, r.db.User); err != nil {
		t.Fatal(err)
	}
	first, _ := r.db.User.GetByUsername(ctx, "ops-admin")
	boss := r.member("boss", "correct horse battery")
	if err := r.db.User.ChangeRole(ctx, boss, database.UserRoleAdmin); err != nil {
		t.Fatal(err)
	}
	disable := func(ctx context.Context) error {
		return r.db.User.ChangeStatus(ctx, first.ID, database.UserStatusDisabled)
	}
	if err := r.Delete(ctx, boss, first.ID, disable); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ops-admin", "another-admin", "Not A Valid Name"} {
		if err := r.EnsureFirstAdmin(ctx, FirstAdmin{Username: name, Password: "x"}, r.db.User); err != nil {
			t.Errorf("%s：%v", name, err)
		}
	}
	if people, _ := r.db.User.ListPeople(ctx); len(people) != 1 || people[0].ID != boss {
		t.Errorf("应当只有 boss：%d 个", len(people))
	}
	if _, err := r.db.Conn.Exec(`DELETE FROM idp_local_passwords`); err != nil {
		t.Fatal(err)
	}
	if err := r.EnsureFirstAdmin(ctx, configured, r.db.User); err != nil {
		t.Fatal(err)
	}
	r.signIn("ops-admin", adminPassword, Client{})
}

// 唯一的管理员用外部账号、现在进不来（那边换了邮箱）：也不按配置建，配置里的初始口令可能早就不该再用了
func TestFirstAdmin_NotWhenTheOnlyAdminIsLockedOut(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "dana", Name: "Dana", UpstreamEmail: "dana@elsewhere.example", Role: database.UserRoleAdmin})
	if usable, err := r.db.User.UsableAdmins(ctx); err != nil || len(usable) != 0 {
		t.Fatalf("（对照）他现在进不来：%v %v", usable, err)
	}
	if err := r.EnsureFirstAdmin(ctx, FirstAdmin{Username: "ops-admin", Password: adminPassword}, r.db.User); err != nil {
		t.Fatal(err)
	}
	if people, _ := r.db.User.ListPeople(ctx); len(people) != 1 {
		t.Errorf("不该多出一个：%d 个", len(people))
	}
}

// 要新建而名字或初始口令不合规则：不建、返回错误（主控启动失败），写清是哪一条，⛔ 不写口令
func TestFirstAdmin_RefusesBadInput(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	for _, c := range []struct{ username, password, want string }{
		{"Ops-Admin", adminPassword, "MASTER_ADMIN_USERNAME"}, {"ab", adminPassword, "MASTER_ADMIN_USERNAME"}, {"ops@example.com", adminPassword, "MASTER_ADMIN_USERNAME"},
		{"ops-admin", "short-pass", "至少 12 个字符"}, {"ops-admin", strings.Repeat("a", 200), "最多 128 个字符"}, {"ops-admin", "Password1234", "太常见"},
		{"ops-admin-team", "ops-admin-team", "不能和账号一样"},
	} {
		err := r.EnsureFirstAdmin(ctx, FirstAdmin{Username: c.username, Password: c.password}, r.db.User)
		if err == nil || !strings.Contains(err.Error(), c.want) || c.password != c.username && strings.Contains(err.Error(), c.password) {
			t.Errorf("%s / %s：%v", c.username, c.want, err)
		}
	}
	if people, _ := r.db.User.ListPeople(ctx); len(people) != 0 {
		t.Errorf("不该建出来：%d 个", len(people))
	}
}

// 导出的日志只带用户编号，⛔ 不带登录名；本地日志照写登录名
func TestFirstAdmin_LogsExportUserIDOnly(t *testing.T) {
	exported, local := loggertest.CaptureExport(t)
	r, ctx := newRig(t), context.Background()
	for range 2 {
		if err := r.EnsureFirstAdmin(ctx, FirstAdmin{Username: "ops-admin", Password: adminPassword}, r.db.User); err != nil {
			t.Fatal(err)
		}
	}
	for _, msg := range []string{"已创建默认管理员", "管理员用户已存在，跳过创建"} {
		rec, ok := exported.Find(msg)
		if !ok {
			t.Fatalf("应记一条 %q", msg)
		}
		for k, v := range rec.Attrs {
			if strings.Contains(v, "ops-admin") {
				t.Errorf("%q 导出的 %s 带着登录名：%q", msg, k, v)
			}
		}
	}
	if strings.Count(local.String(), "username=ops-admin") != 2 {
		t.Errorf("本地日志照写登录名：%q", local.String())
	}
}
