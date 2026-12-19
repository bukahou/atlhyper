package sqlite

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/common/logger/loggertest"
)

func withAdminConfig(t *testing.T, username string) {
	t.Helper()
	saved := config.GlobalConfig.Admin
	t.Cleanup(func() { config.GlobalConfig.Admin = saved })
	config.GlobalConfig.Admin = config.AdminConfig{Username: username, Password: "placeholder-admin-pass"}
}

// 新库建第一个管理员：账号不合账号规则（大写、太短、带 @）时启动失败，不建这一行；合规则的照常建
func TestInitDefaultAdmin_RejectsNonConformingUsername(t *testing.T) {
	for _, name := range []string{"Ops-Admin", "ab", "ops@example.com"} {
		withAdminConfig(t, name)
		db := openTestDB(t)
		if err := migrate(db); err == nil {
			t.Errorf("%q：应启动失败", name)
		}
		if n := scalar(t, db, "SELECT COUNT(*) FROM users"); n != "0" {
			t.Errorf("%q：不该建管理员，users 有 %s 行", name, n)
		}
	}

	// 阳性对照
	withAdminConfig(t, "ops-admin")
	db := openTestDB(t)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM users WHERE username = 'ops-admin' AND role = 3"); n != "1" {
		t.Errorf("应建出管理员：%s", n)
	}
}

// 已有的管理员行（改版前按不合规则的账号建的）：照常启动，行不动
func TestInitDefaultAdmin_KeepsExistingNonConformingRow(t *testing.T) {
	withAdminConfig(t, "ops-admin")
	db := openTestDB(t)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE users SET username = 'Ops-Admin' WHERE username = 'ops-admin'"); err != nil {
		t.Fatal(err)
	}
	withAdminConfig(t, "Ops-Admin")
	if err := migrate(db); err != nil {
		t.Fatalf("已有的管理员行应照常启动：%v", err)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM users WHERE username = 'Ops-Admin'"); n != "1" {
		t.Errorf("已有的行应原样：%s", n)
	}
}

// 建默认管理员、之后每次启动「已存在」的那条：导出的只带用户编号，⛔ 不带登录名；本地日志照写登录名
func TestInitDefaultAdmin_LogsExportUserIDOnly(t *testing.T) {
	exported, local := loggertest.CaptureExport(t)
	withAdminConfig(t, "ops-admin")
	db := openTestDB(t)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	id := scalar(t, db, "SELECT id FROM users WHERE username = 'ops-admin'")
	for _, msg := range []string{"已创建默认管理员", "管理员用户已存在，跳过创建"} {
		rec, ok := exported.Find(msg)
		if !ok {
			t.Fatalf("应记一条 %q", msg)
		}
		if rec.Attrs["user_id"] != id {
			t.Errorf("%q 导出的应带用户编号 %s：%v", msg, id, rec.Attrs)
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
