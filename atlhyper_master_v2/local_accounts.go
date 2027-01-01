package atlhyper_master_v2

import (
	"context"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/accountmail"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/membership"
	"AtlHyper/atlhyper_master_v2/auth/programaccess"
	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/service/operations"
)

// newSessions 网页登录的会话，三个期限与隔几天回外部登录那边确认一次照配置
func newSessions(cfg *config.AppConfig, db *database.DB) *session.Manager {
	return session.NewSessionManager(session.Config{
		Secret: cfg.JWT.SecretKey, AccessTTL: cfg.Session.AccessTTL,
		IdleTimeout: cfg.Session.IdleTimeout, MaxLifetime: cfg.Session.MaxLifetime,
		Reconfirm: reconfirmSchedule(cfg),
	}, db.AuthSessions)
}

// newAccountMail 给成员寄信
func newAccountMail(cfg *config.AppConfig, db *database.DB) *accountmail.Mailer {
	return accountmail.NewMailer(accountMailConfig(cfg, db))
}

// accountMailConfig 用设置里的发件服务器
func accountMailConfig(cfg *config.AppConfig, db *database.DB) accountmail.Config {
	return accountmail.Config{SMTP: db.NotifySMTP, Log: db.AccountMail, PublicURL: cfg.Server.PublicURL}
}

// newLocalAccounts 本地账号，核对它的表结构版本够，还没有管理员时建出配置里的第一个；
// 验证码由 mail 寄，口令换了之后连着的外部程序由 programs 断开
func newLocalAccounts(ctx context.Context, cfg *config.AppConfig, db *database.DB, sessions localaccounts.Sessions, programs *programaccess.ProgramAccess, mail *accountmail.Mailer) (*localaccounts.LocalAccounts, error) {
	accounts, err := localaccounts.NewLocalAccounts(localAccountsConfig(cfg, db, sessions, programs, mail))
	if err != nil {
		return nil, err
	}
	if err := accounts.CheckSchema(ctx); err != nil {
		return nil, err
	}
	if err := accounts.EnsureFirstAdmin(ctx, localaccounts.FirstAdmin{Username: cfg.Admin.Username, Password: cfg.Admin.Password, DisplayName: cfg.Admin.DisplayName}, db.User); err != nil {
		return nil, err
	}
	if cfg.Server.ClientIPHeader == "" {
		log.Info("没配 MASTER_GATEWAY_CLIENT_IP_HEADER：认不准请求来自哪个地址，登录只按账号锁、不按来源锁")
	}
	return accounts, nil
}

func localAccountsConfig(cfg *config.AppConfig, db *database.DB, sessions localaccounts.Sessions, programs *programaccess.ProgramAccess, mail *accountmail.Mailer) localaccounts.Config {
	return localaccounts.Config{
		DB: db.Conn, Users: db.LocalAccount, Sessions: sessions, Roster: membership.NewMembership(db.Members), Mail: mail,
		RootKey: cfg.Encryption.Key, PreviousRootKeys: cfg.Encryption.PreviousKeys,
		SourceKnown: cfg.Server.ClientIPHeader != "", PublicURL: cfg.Server.PublicURL,
		CredentialsReplaced: programs.DisconnectAll,
	}
}

// newMemberService 成员管理：加进名单、改等级、停用……换了邮箱的通知由 mail 寄
func newMemberService(cfg *config.AppConfig, db *database.DB, sessions *session.Manager, accounts *localaccounts.LocalAccounts, programs *programaccess.ProgramAccess, mail *accountmail.Mailer) *operations.UserService {
	return operations.NewUserService(db.User, sessions, accounts, programs, recentIdentity(cfg, sessions), membership.NewMembership(db.Members), mail)
}

// recentIdentity 能让别人变成某个人、多出一个管理员、留一条长期的路的几件事，动手前要刚确认过是本人
func recentIdentity(cfg *config.AppConfig, sessions operations.SignInClock) operations.RecentIdentity {
	var names []string
	for _, p := range cfg.OIDC.Providers() {
		names = append(names, p.Name)
	}
	return operations.NewRecentIdentity(sessions, names...)
}
