package repo_test

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
)

// 由部署配置给了：谁读都是那一份，存不进去；库里那一行不读（解不开也不碍事）、不动，去掉部署配置就又用它
func TestNotifySMTP_Deployed(t *testing.T) {
	db := openNotifyTestDB(t)
	ctx := context.Background()
	if err := db.NotifySMTP.Save(ctx, &database.NotifySMTP{Host: "stored.example.com", Port: 465, User: "ops@example.com", Password: testSMTPPassword, TLS: true}); err != nil {
		t.Fatal(err)
	}
	row := func() (config, updatedAt string) {
		if err := db.Conn.QueryRow("SELECT config, updated_at FROM notify_smtp").Scan(&config, &updatedAt); err != nil {
			t.Fatal(err)
		}
		return config, updatedAt
	}
	config, updatedAt := row()

	given := database.NotifySMTP{Host: "smtp.example.com", Port: 587, User: "placeholder-smtp-user", Password: "placeholder-smtp-password", TLS: true, FromAddress: "noreply@example.com"}
	repo.Init(db, sqlite.NewDialect(), repo.WithDeployedNotifySMTP(&given))
	want := given
	want.Deployed = true
	for range 2 { // 拿到的人改了它，不影响下一个来读的
		got, err := db.NotifySMTP.Get(ctx)
		if err != nil || *got != want {
			t.Fatalf("应是部署配置给的那一份（%v）", err)
		}
		got.Host = "changed.example.com"
	}
	if err := db.NotifySMTP.Save(ctx, &database.NotifySMTP{Host: "other.example.com", Port: 465, User: "x", Password: "y"}); !errors.Is(err, database.ErrNotifySMTPDeployed) {
		t.Errorf("应存不进去：%v", err)
	}
	if c, u := row(); c != config || u != updatedAt {
		t.Error("库里那一行被动过")
	}

	repo.Init(db, sqlite.NewDialect(), repo.WithDeployedNotifySMTP(nil))
	if got, err := db.NotifySMTP.Get(ctx); err != nil || got == nil || got.Host != "stored.example.com" || got.Deployed {
		t.Errorf("去掉之后应回到库里那一份：%v", err)
	}
}
