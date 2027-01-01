package atlhyper_master_v2

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/externallogin"
	"AtlHyper/atlhyper_master_v2/auth/membership"
	"AtlHyper/atlhyper_master_v2/auth/reconfirm"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// newExternalLogin 外部登录；没启用时返回 nil。不连上游（连不连得上都照常启动，Run 时在后台取它的发现文档）
func newExternalLogin(cfg *config.AppConfig, db *database.DB, users externallogin.UserReader, signOut externallogin.SignOut, sessions handler.SessionStarter) (*externallogin.ExternalLogin, error) {
	if !cfg.OIDC.Enabled() {
		return nil, nil
	}
	loginConfig := externalLoginConfig(cfg, db, users, signOut, sessions)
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
			"trustedDomains", len(p.TrustedDomains), "reauthDays", p.ReauthDays)
	}
	return module, nil
}

// openUpstreams 现在开着的几家的签发方，就是记在外部身份上的那一个
func openUpstreams(cfg *config.AppConfig) []string {
	var issuers []string
	for _, p := range cfg.OIDC.Providers() {
		issuers = append(issuers, p.IdentityIssuer())
	}
	return issuers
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

func externalLoginConfig(cfg *config.AppConfig, db *database.DB, users externallogin.UserReader, signOut externallogin.SignOut, sessions handler.SessionStarter) externallogin.Config {
	var providers []externallogin.Provider
	for _, p := range cfg.OIDC.Providers() {
		providers = append(providers, externallogin.Provider{ID: p.Name, DisplayName: p.DisplayName, Issuer: p.Issuer, IdentityKey: p.IdentityIssuer(),
			ClientID: p.ClientID, ClientSecret: p.ClientSecret, TrustedDomains: p.TrustedDomains})
	}
	return externallogin.Config{
		PublicURL: cfg.Server.PublicURL, Providers: providers, CookieSecret: cfg.OIDC.CookieSecret,
		ClientIPHeader: cfg.Server.ClientIPHeader,
		Accounts:       db.SocialAccount, Members: membership.NewMembership(db.Members), SignOut: signOut, Users: users,
		StartSession: handler.StartSessionCookie(sessions, time.Now),
		Recorder:     externalLoginAudit{db.Audit},
	}
}

// externalLoginAudit 回调请求的主体是访客、一律 302：是谁、成没成、为什么由这里交给审计
type externalLoginAudit struct{ audit database.AuditRepository }

func (externalLoginAudit) SignedIn(ctx context.Context, user *database.User) {
	recordAuditPerson(ctx, user)
	middleware.RecordAuditOutcome(ctx, true)
}

// Rejoined 没有人在动手：由系统记一条换邮箱，写明从哪个换到哪个、现在是几级、新的那一行是谁加的
func (a externalLoginAudit) Rejoined(ctx context.Context, user *database.User, joined *membership.Rejoined) {
	detail, err := json.Marshal(struct {
		database.EmailChange
		Role    int    `json:"role"`
		AddedBy string `json:"addedBy"`
	}{database.EmailChange{From: joined.Was, To: user.Email}, joined.Role, joined.AddedBy})
	if err == nil {
		err = a.audit.Create(context.WithoutCancel(ctx), database.SystemAudit(database.AuditActionChangeEmail, "user", user.LabelInside(), detail))
	}
	if err != nil {
		log.Error("换了邮箱的人并回了原来的账号，审计没写成", "user_id", user.ID, "err", err)
	}
}

func (externalLoginAudit) Refused(ctx context.Context, user *database.User, reason string) {
	if user != nil {
		recordAuditPerson(ctx, user)
	}
	middleware.RecordAuditReason(ctx, reason)
}

func recordAuditPerson(ctx context.Context, user *database.User) {
	middleware.RecordAuditSubject(ctx, user.ID, user.LabelInside(), user.Role)
	middleware.RecordAuditTarget(ctx, "", user.LabelInside())
}
