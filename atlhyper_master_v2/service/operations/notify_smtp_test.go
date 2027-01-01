package operations

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
)

func smtpUpdateRequest(password string) *model.UpdateNotifySMTPRequest {
	return &model.UpdateNotifySMTPRequest{Host: " smtp.example.com ", Port: 587, User: "ops@example.com",
		Password: password, TLS: true, FromAddress: ""}
}

func TestUpdateNotifySMTP_FirstSaveRequiresPassword(t *testing.T) {
	svc, db := newNotifyTestService(t)
	ctx := context.Background()
	if err := svc.UpdateNotifySMTP(ctx, confirmedAdmin, smtpUpdateRequest("")); !errors.Is(err, model.ErrInvalidNotifyInput) {
		t.Fatalf("第一次保存不带密码应被拒绝，实际 %v", err)
	}
	if stored, _ := db.NotifySMTP.Get(ctx); stored != nil {
		t.Fatalf("被拒绝时不应落库: %+v", stored)
	}

	if err := svc.UpdateNotifySMTP(ctx, confirmedAdmin, smtpUpdateRequest(notifyTestPassword)); err != nil {
		t.Fatal(err)
	}
	stored, _ := db.NotifySMTP.Get(ctx)
	if stored == nil || stored.Host != "smtp.example.com" || stored.Password != notifyTestPassword || !stored.Configured() {
		t.Fatalf("保存的设置不对（主机应去掉首尾空白）: host=%q configured=%v", stored.Host, stored.Configured())
	}
}

// 密码留空 = 保持原值；其余字段以请求为准；给了新密码则替换
func TestUpdateNotifySMTP_BlankPasswordKeepsStoredValue(t *testing.T) {
	svc, db := newNotifyTestService(t)
	ctx := context.Background()
	if err := svc.UpdateNotifySMTP(ctx, confirmedAdmin, smtpUpdateRequest(notifyTestPassword)); err != nil {
		t.Fatal(err)
	}

	update := smtpUpdateRequest("")
	update.User, update.FromAddress = "alerts@example.com", "alerts@example.com"
	if err := svc.UpdateNotifySMTP(ctx, confirmedAdmin, update); err != nil {
		t.Fatal(err)
	}
	stored, _ := db.NotifySMTP.Get(ctx)
	if stored.User != "alerts@example.com" || stored.FromAddress != "alerts@example.com" || stored.Password != notifyTestPassword {
		t.Errorf("密码留空应保持原值、其余字段应更新: user=%s from=%s", stored.User, stored.FromAddress)
	}

	if err := svc.UpdateNotifySMTP(ctx, confirmedAdmin, smtpUpdateRequest(notifyTestPassword+"-rotated")); err != nil {
		t.Fatal(err)
	}
	stored, _ = db.NotifySMTP.Get(ctx)
	if stored.Password != notifyTestPassword+"-rotated" {
		t.Error("给了新密码应替换")
	}
}

// 密码会发往别处的改动（主机、端口、加密方式）要重新填密码，不填就拒绝、什么都不存；同一个服务器的别的写法不算
func TestUpdateNotifySMTP_NewServerNeedsPassword(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		change func(*model.UpdateNotifySMTPRequest)
		again  bool
	}{
		"主机":     {func(r *model.UpdateNotifySMTPRequest) { r.Host = "mail.example.net" }, true},
		"端口":     {func(r *model.UpdateNotifySMTPRequest) { r.Port = 465 }, true},
		"加密方式":   {func(r *model.UpdateNotifySMTPRequest) { r.TLS = false }, true},
		"主机的大小写": {func(r *model.UpdateNotifySMTPRequest) { r.Host = "SMTP.example.com" }, false},
	} {
		svc, db := newNotifyTestService(t)
		if err := svc.UpdateNotifySMTP(ctx, confirmedAdmin, smtpUpdateRequest(notifyTestPassword)); err != nil {
			t.Fatal(err)
		}
		update := smtpUpdateRequest("")
		c.change(update)
		err := svc.UpdateNotifySMTP(ctx, confirmedAdmin, update)
		var problem *model.InputProblem
		refused := errors.As(err, &problem) && problem.Field == "password" && problem.Problem == model.ProblemSecretAgain
		stored, _ := db.NotifySMTP.Get(ctx)
		if refused != c.again || !c.again && err != nil || c.again && (stored.Host != "smtp.example.com" || stored.Port != 587 || !stored.TLS) {
			t.Errorf("%s：err = %v，存着的 %s:%d", name, err, stored.Host, stored.Port)
		}
		update.Password = notifyTestPassword + "-new"
		if err := svc.UpdateNotifySMTP(ctx, confirmedAdmin, update); err != nil {
			t.Errorf("%s：重新填了密码应能存：%v", name, err)
		}
	}
}

func TestUpdateNotifySMTP_InvalidInput(t *testing.T) {
	svc, _ := newNotifyTestService(t)
	bad := smtpUpdateRequest(notifyTestPassword)
	bad.Port = 0
	if err := svc.UpdateNotifySMTP(context.Background(), confirmedAdmin, bad); !errors.Is(err, model.ErrInvalidNotifyInput) {
		t.Fatalf("端口为 0 应被拒绝，实际 %v", err)
	}
}

// 没刚确认过是本人的（登录很久了、服务账号、不知道是谁）不给改，什么都不存；这一条先于核对填的内容
func TestUpdateNotifySMTP_ConfirmFirst(t *testing.T) {
	svc, db := newNotifyTestService(t)
	bad := smtpUpdateRequest(notifyTestPassword)
	bad.Port = 0
	for who, by := range map[string]model.Operator{
		"登录很久了": {UserID: 1, Kind: database.UserKindLocal, AuthenticatedAt: serviceAccountOpsNow.Add(-time.Hour)},
		"服务账号":  {UserID: 7, Kind: database.UserKindService},
		"没有这个人": {AuthenticatedAt: serviceAccountOpsNow},
	} {
		for _, req := range []*model.UpdateNotifySMTPRequest{smtpUpdateRequest(notifyTestPassword), bad} {
			var need *model.ReauthRequired
			if err := svc.UpdateNotifySMTP(t.Context(), by, req); !errors.As(err, &need) {
				t.Errorf("%s：%v", who, err)
			}
		}
	}
	if stored, _ := db.NotifySMTP.Get(t.Context()); stored != nil {
		t.Errorf("不该存：%+v", stored)
	}
}

// 由部署配置给的：谁来改、填得对不对都一样不给改，也不先要他确认是本人（确认了还是改不了）
func TestUpdateNotifySMTP_DeployedIsRefused(t *testing.T) {
	_, db := newNotifyTestService(t)
	repo.Init(db, sqlite.NewDialect(), repo.WithDeployedNotifySMTP(&database.NotifySMTP{Host: "smtp.example.com", Port: 587, User: "placeholder-smtp-user", Password: notifyTestPassword, TLS: true, FromAddress: "noreply@example.com"}))
	svc := NewNotifyService(NotifyRepos{SMTP: db.NotifySMTP}, NewRecentIdentity(justNow{}))
	bad := smtpUpdateRequest("")
	bad.Port = 0
	for who, by := range map[string]model.Operator{"刚确认过": confirmedAdmin, "登录很久了": {UserID: 1, Kind: database.UserKindLocal, AuthenticatedAt: serviceAccountOpsNow.Add(-time.Hour)}} {
		for _, req := range []*model.UpdateNotifySMTPRequest{smtpUpdateRequest("another-placeholder"), bad} {
			if err := svc.UpdateNotifySMTP(t.Context(), by, req); !errors.Is(err, database.ErrNotifySMTPDeployed) {
				t.Errorf("%s：%v", who, err)
			}
		}
	}
	var rows int
	if err := db.Conn.QueryRow("SELECT COUNT(*) FROM notify_smtp").Scan(&rows); err != nil || rows != 0 {
		t.Errorf("库里不该多出来：%d %v", rows, err)
	}
}
