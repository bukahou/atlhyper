// atlhyper_master_v2/gateway/middleware/auth.go
// 角色常量（访问令牌的签发与核对见 auth/session，请求主体解析见 principal.go）
package middleware

import "AtlHyper/atlhyper_master_v2/database"

// 角色常量（数值越大权限越高；权限集合见 permission.go）
const (
	RoleMember   = 0 // 访客与新注册成员：权限完全相同
	RoleViewer   = 1
	RoleOperator = 2
	RoleAdmin    = database.UserRoleAdmin
)
