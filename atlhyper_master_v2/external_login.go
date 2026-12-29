package atlhyper_master_v2

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/externallogin"
	"AtlHyper/atlhyper_master_v2/auth/reconfirm"
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/service/operations"
)

// newExternalLogin 外部登录；没启用时返回 nil。不连上游（连不连得上都照常启动，Run 时在后台取它的发现文档）
func newExternalLogin(cfg *config.AppConfig, db *database.DB, users externallogin.UserReader, applicants *operations.ApplicantService, sessions handler.SessionStarter) (*externallogin.ExternalLogin, error) {
	if !cfg.OIDC.Enabled() {
		return nil, nil
	}
	loginConfig := externalLoginConfig(cfg, db, users, applicants, sessions)
	module, err := externallogin.NewExternalLogin(loginConfig)
	if err != nil {
		return nil, externalLoginProblem(err)
	}
	for _, p := range cfg.OIDC.Providers() {
		callback, err := loginConfig.CallbackURL(p.Name)
		if err != nil {
			return nil, fmt.Errorf("算外部登录的回调地址: %w", err)
		}
		log.Info("外部登录已启用：回调地址要与在那边登记的逐字一致", "provider", p.Name, "issuer", p.Issuer, "callback", callback,
			"trustedDomains", len(p.TrustedDomains), "reauthDays", p.ReauthDays,
			"allowedEmails", len(cfg.OIDC.AllowedEmails), "allowedDomains", len(cfg.OIDC.AllowedDomains))
	}
	return module, nil
}

// externalLoginProblem 装不起来是配置写错了：写明是哪几项
func externalLoginProblem(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("初始化外部登录（MASTER_PUBLIC_URL 与 MASTER_OIDC_*）: %w", err)
}

// reconfirmSchedule 用外部账号登录的人隔几天要回那边确认一次，照配置里的天数
func reconfirmSchedule(cfg *config.AppConfig) *reconfirm.Schedule {
	every := map[string]time.Duration{}
	for _, p := range cfg.OIDC.Providers() {
		every[p.Name] = time.Duration(p.ReauthDays) * 24 * time.Hour
	}
	return reconfirm.NewSchedule(every)
}

// applyLimit 配置里限制的谁能来申请
func applyLimit(cfg *config.AppConfig) externallogin.AllowList {
	return externallogin.AllowList{Emails: cfg.OIDC.AllowedEmails, Domains: cfg.OIDC.AllowedDomains}
}

func externalLoginConfig(cfg *config.AppConfig, db *database.DB, users externallogin.UserReader, applicants *operations.ApplicantService, sessions handler.SessionStarter) externallogin.Config {
	var providers []externallogin.Provider
	for _, p := range cfg.OIDC.Providers() {
		providers = append(providers, externallogin.Provider{ID: p.Name, DisplayName: p.DisplayName, Issuer: p.Issuer, IdentityKey: p.IdentityIssuer(),
			ClientID: p.ClientID, ClientSecret: p.ClientSecret, TrustedDomains: p.TrustedDomains})
	}
	return externallogin.Config{
		PublicURL: cfg.Server.PublicURL, Providers: providers, CookieSecret: cfg.OIDC.CookieSecret,
		Allowed:        applyLimit(cfg),
		ClientIPHeader: cfg.Server.ClientIPHeader,
		Accounts:       db.SocialAccount, Applicants: db.Applicants, Users: users,
		StartSession: handler.StartSessionCookie(sessions, time.Now),
		Recorder:     externalLoginAudit{applicants},
	}
}

// externalLoginAudit 回调请求的主体是访客、一律 302：是谁、成没成、为什么由这里交给审计
type externalLoginAudit struct{ applicants *operations.ApplicantService }

func (externalLoginAudit) SignedIn(ctx context.Context, user *database.User) {
	recordAuditPerson(ctx, user)
	middleware.RecordAuditOutcome(ctx, true)
}

func (a externalLoginAudit) Preapproved(ctx context.Context, user *database.User, used *database.PreapprovedEmail) {
	a.applicants.RecordPreapprovedEntry(ctx, user, used)
}

func (externalLoginAudit) Applied(ctx context.Context, user *database.User) {
	middleware.RecordAuditAs(ctx, database.AuditActionApply, database.AuditResourceApplication)
	recordAuditPerson(ctx, user)
	middleware.RecordAuditOutcome(ctx, true)
}

func (externalLoginAudit) Refused(ctx context.Context, user *database.User, reason string) {
	if user != nil {
		recordAuditPerson(ctx, user)
	}
	middleware.RecordAuditReason(ctx, reason)
}

func recordAuditPerson(ctx context.Context, user *database.User) {
	middleware.RecordAuditSubject(ctx, user.ID, user.Label(), user.Role)
	middleware.RecordAuditTarget(ctx, "", user.Label())
}
