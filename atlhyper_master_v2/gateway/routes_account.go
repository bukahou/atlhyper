package gateway

import (
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	accountHandler "AtlHyper/atlhyper_master_v2/gateway/handler/account"
	adminHandler "AtlHyper/atlhyper_master_v2/gateway/handler/admin"
)

// registerAccountRoutes 登录、凭设定码设密码、续期与退出，与本人自己的账号
func (r *Router) registerAccountRoutes(sessionH *handler.SessionHandler) {
	accountH := accountHandler.NewAccountHandler(r.localAccounts, config.GlobalConfig.Server.ClientIPHeader)
	r.open(mGet, "/api/v2/auth/account-rules", accountH.GetRules)
	r.openCredentials(mPost, "/api/v2/user/login", "login", "user", accountH.Login)               // 成功、失败、锁住都记
	r.openCredentials(mPost, "/api/v2/auth/setup", "use", "setup_code", accountH.AcceptSetupCode) // 凭设定码设密码
	// 本人自己的账号：要登录、不看等级
	r.routeOwnAccount(mPost, "/api/v2/auth/account/password", "update", "password", accountH.ChangePassword)
	r.routeOwnAccount(mPost, "/api/v2/auth/session/confirm", "confirm", "user", accountH.Confirm)
	// 登录的续期与退出：凭 Cookie 里的刷新令牌（路径只限这两个）。续期只在认出刷新令牌被重复使用时记审计，
	// 退出只在确实作废了一条会话时记（不带会话的请求不写审计）；
	// 不按登录的次数限（刷新令牌是 256 位随机数，没有可猜的；每次打开页面都要续一次），照全站的上限
	r.openAuditedOnDemand(mPost, "/api/v2/auth/session/refresh", "revoke", "session", sessionH.Refresh)
	r.openAuditedOnDemand(mPost, "/api/v2/auth/session/logout", "logout", "user", sessionH.Logout)
}

// registerMemberRoutes 成员管理
func (r *Router) registerMemberRoutes(userH *adminHandler.UserHandler) {
	r.route(mGet, pUserManage, "/api/v2/user/list", userH.List)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/register", "create", "user", userH.Register)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/update-role", "update", "user", userH.UpdateRole)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/update-status", "update", "user", userH.UpdateStatus)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/delete", "delete", "user", userH.Delete)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/setup-code", "create", "setup_code", userH.IssueSetupCode)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/unlock", "unlock", "user", userH.Unlock)
}
