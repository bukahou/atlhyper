package gateway

import (
	accountHandler "AtlHyper/atlhyper_master/api/gateway/handler/account"
	adminHandler "AtlHyper/atlhyper_master/api/gateway/handler/admin"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
)

// registerSignInRoutes 我是谁、权限表、登录（本地账号与外部登录）、本人的账号、成员管理
func (r *Router) registerSignInRoutes() {
	userH := adminHandler.NewUserHandler(r.service, r.service)
	sessionH := accountHandler.NewSessionHandler(r.sessions)
	authMeH := accountHandler.NewAuthMeHandler(r.service, r.localAccounts)
	r.open(mGet, "/api/v2/auth/me", authMeH.Get)
	r.open(mGet, "/api/v2/auth/permissions", accountHandler.GetPermissionTable)
	r.registerAccountRoutes(sessionH)
	// 外部登录：providers 恒注册（未启用时返回空列表，登录页据此不显示按钮）。
	// 按模块条件注册的组（这里、AI 对话、GitHub）在 FullRouteTable 与测试路由器里都要打开，否则规格与权限守卫看不到
	r.open(mGet, "/api/v2/auth/providers", r.externalLogin.Providers)
	if r.externalLogin != nil {
		r.open(mGet, externallogin.Mount+"/federation/{provider}/start", loginLimited(r.externalLogin.Begin))
		r.openAudited(mGet, externallogin.Mount+"/federation/{provider}/callback", "login", "user", r.externalLogin.Finish)
		r.open(mGet, externallogin.RefusedAccountPath, r.externalLogin.RefusedAccount)
	}
	r.registerMemberRoutes(userH)
}

// registerAccountRoutes 登录、设密码、续期与退出，与本人自己的账号
func (r *Router) registerAccountRoutes(sessionH *accountHandler.SessionHandler) {
	accountH := accountHandler.NewAccountHandler(r.localAccounts, config.GlobalConfig.Server.ClientIPHeader)
	r.open(mGet, "/api/v2/auth/account-rules", accountH.GetRules)
	r.openCredentials(mPost, "/api/v2/user/login", "login", "user", accountH.Login)               // 成功、失败、锁住都记
	r.openCredentials(mPost, "/api/v2/auth/setup", "use", "setup_code", accountH.AcceptSetupCode) // 凭注册链接里的设定码设密码
	// 凭寄到邮箱的验证码设密码：第一次来与忘了密码是同一条路
	r.openMailCode("/api/v2/auth/password/start", accountH.StartPassword)
	r.openCredentials(mPost, "/api/v2/auth/password/finish", "use", "mail_code", accountH.FinishPassword)
	// 本人自己的账号：要登录、不看等级
	r.routeOwnAccount(mPost, "/api/v2/auth/account/password", "update", "password", accountH.ChangePassword)
	r.routeOwnAccount(mPost, "/api/v2/auth/account/password/code", "create", "mail_code", accountH.SendOwnPasswordCode)
	r.routeOwnAccount(mPost, "/api/v2/auth/account/name", "update", "user", accountH.Rename)
	r.routeOwnAccount(mPost, "/api/v2/auth/account/email/start", "create", "mail_code", accountH.StartOwnEmail)
	r.routeOwnAccount(mPost, "/api/v2/auth/account/email/finish", database.AuditActionChangeEmail, "user", accountH.FinishOwnEmail)
	r.routeOwnAccount(mPost, "/api/v2/auth/session/confirm", "confirm", "user", accountH.Confirm)
	r.routeOwnAction(mPost, "/api/v2/auth/account/end-other-logins", "revoke", "session", accountHandler.NewLoginsHandler(r.service, r.sessions).EndOthers)
	programsH := accountHandler.NewProgramsHandler(r.programs, r.sessions, r.mcpVisibleTo)
	r.routeOwn(mGet, "/api/v2/auth/account/programs", programsH.List)
	r.routeOwnProgram(mPost, "/api/v2/auth/account/programs/disconnect", "disconnect", programsH.Disconnect)
	r.routeOwnProgram(mPost, "/api/v2/auth/account/programs/disconnect-all", "disconnect", programsH.DisconnectAll)
	// 允许页：问什么、允许、拒绝。没打开 MCP 入口时回 404
	r.routeOwn(mPost, "/api/v2/auth/connect/request", programsH.Continue)
	r.routeOwnProgram(mPost, "/api/v2/auth/connect/allow", "allow", programsH.Allow)
	r.routeOwnProgram(mPost, "/api/v2/auth/connect/deny", "deny", programsH.Deny)
	// 登录的续期与退出：凭 Cookie 里的刷新令牌（路径只限这两个）。续期只在认出刷新令牌被重复使用时记审计，
	// 退出只在确实作废了一条会话时记（不带会话的请求不写审计）；
	// 不按登录的次数限（刷新令牌是 256 位随机数，没有可猜的；每次打开页面都要续一次），照全站的上限
	r.openAuditedOnDemand(mPost, "/api/v2/auth/session/refresh", "revoke", "session", sessionH.Refresh)
	r.openAuditedOnDemand(mPost, "/api/v2/auth/session/logout", "logout", "user", sessionH.Logout)
}

// registerMemberRoutes 成员管理
func (r *Router) registerMemberRoutes(userH *adminHandler.UserHandler) {
	r.route(mGet, pUserManage, "/api/v2/user/list", userH.List)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/add", "create", "user", userH.Add)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/change-email", database.AuditActionChangeEmail, "user", userH.ChangeEmail)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/update-role", "update", "user", userH.UpdateRole)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/update-status", "update", "user", userH.UpdateStatus)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/delete", "delete", "user", userH.Delete)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/setup-code", "create", "setup_code", userH.IssueSetupCode)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/end-logins", "revoke", "session", userH.EndLogins)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/unlock", "unlock", "user", userH.Unlock)
}
