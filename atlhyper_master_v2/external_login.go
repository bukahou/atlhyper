package atlhyper_master_v2

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/externallogin"
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// newExternalLogin 外部登录；没启用时返回 nil。不连上游（连不连得上都照常启动，Run 时在后台取它的发现文档）
func newExternalLogin(cfg *config.AppConfig, db *database.DB, users externallogin.UserReader, sessions handler.SessionStarter) (*externallogin.ExternalLogin, error) {
	if !cfg.OIDC.Enabled() {
		return nil, nil
	}
	o, loginConfig := cfg.OIDC, externalLoginConfig(cfg, db, users, sessions)
	module, err := externallogin.NewExternalLogin(loginConfig)
	if err != nil {
		return nil, externalLoginProblem(err)
	}
	callback, err := loginConfig.CallbackURL()
	if err != nil {
		return nil, fmt.Errorf("算外部登录的回调地址: %w", err)
	}
	log.Info("外部登录已启用：回调地址要与在那边登记的逐字一致", "provider", o.ProviderID, "issuer", o.Issuer, "callback", callback,
		"allowedEmails", len(o.AllowedEmails), "allowedDomains", len(o.AllowedDomains))
	return module, nil
}

// externalLoginProblem 装不起来是配置写错了：写明是哪几项
func externalLoginProblem(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("初始化外部登录（MASTER_PUBLIC_URL 与 MASTER_OIDC_*）: %w", err)
}

func externalLoginConfig(cfg *config.AppConfig, db *database.DB, users externallogin.UserReader, sessions handler.SessionStarter) externallogin.Config {
	o := cfg.OIDC
	return externallogin.Config{
		PublicURL: cfg.Server.PublicURL, ProviderID: o.ProviderID, DisplayName: o.DisplayName,
		Issuer: o.Issuer, IdentityKey: o.IdentityIssuer(),
		ClientID: o.ClientID, ClientSecret: o.ClientSecret, CookieSecret: o.CookieSecret,
		Allowed:        externallogin.AllowList{Emails: o.AllowedEmails, Domains: o.AllowedDomains},
		ClientIPHeader: cfg.Server.ClientIPHeader,
		Accounts:       db.SocialAccount, Users: users,
		StartSession: handler.StartSessionCookie(sessions, time.Now),
		// 回调请求的主体是访客、一律 302：登录成功的人与结果由这里交给审计
		OnSignIn: func(ctx context.Context, user *database.User) {
			middleware.RecordAuditSubject(ctx, user.ID, user.Label(), user.Role)
			middleware.RecordAuditTarget(ctx, "", user.Label())
			middleware.RecordAuditOutcome(ctx, true)
		},
	}
}
