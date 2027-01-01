package gateway

import (
	"strings"

	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/code/github"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/store/database"
)

// RouteDecl 一条已注册路由的声明（只读副本），供离线工具列出路由表
type RouteDecl struct {
	Method string `json:"method"`
	// Path 规格里的写法（见 specPath）
	Path string `json:"path"`
	// Permission 所需权限；空 = 无需主体（open 注册的路由），PermissionSignedIn = 要登录、不看等级
	Permission string `json:"permission"`
	Audited    bool   `json:"audited"`
}

// PermissionSignedIn 要登录、不看等级的路由在路由表与规格里的写法（不是权限表里的权限）
const PermissionSignedIn = "signed-in"

// RegisteredRoutes 已注册的全部路由，按注册顺序；Handler() 注册之后才有
func (r *Router) RegisteredRoutes() []RouteDecl {
	out := make([]RouteDecl, 0, len(r.specs))
	for _, s := range r.specs {
		permission := string(s.perm)
		if s.signedIn {
			permission = PermissionSignedIn
		}
		out = append(out, RouteDecl{Method: s.method, Path: specPath(s.path), Permission: permission, Audited: s.audited})
	}
	return out
}

// 以下替身只为让路由注册走完：注册时只取处理函数，不调用任何方法（真处理请求会因为里面是空接口而崩）
type (
	listingService  struct{ service.Service }
	listingAI       struct{ ai.AIService }
	listingGitHub   struct{ github.Client }
	listingSessions struct{ Sessions }
)

// FullRouteTable 可选模块全部打开时的路由表：只注册、不处理请求。
// AI 对话、GitHub、外部登录这几组只在模块存在时才注册，规格守卫测试与对账工具都从这里取，那几组才不会漏检。
// registerRoutes 新增按模块条件注册的一组时，要在这里（与测试路由器 testRouterWithStub）把那个模块也打开
func FullRouteTable() []RouteDecl {
	r := NewRouter(listingService{}, &database.DB{}, listingAI{}, nil, listingGitHub{}, listingSessions{})
	r.SetExternalLogin(&externallogin.ExternalLogin{})
	r.Handler()
	return r.RegisteredRoutes()
}

// specPath 路由模式在规格里的路径：Go 的 {$}（只认带斜杠的那一个路径）在规格里就是以 / 结尾的路径
func specPath(pattern string) string {
	return strings.TrimSuffix(pattern, "{$}")
}
