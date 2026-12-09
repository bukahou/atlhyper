package gateway

import "strings"

// RouteDecl 一条已注册路由的声明（只读副本），供离线工具列出路由表
type RouteDecl struct {
	Method string `json:"method"`
	// Path 规格里的写法（见 specPath）
	Path string `json:"path"`
	// Permission 所需权限；空 = 无需主体（open 注册的路由）
	Permission string `json:"permission"`
	Audited    bool   `json:"audited"`
}

// RegisteredRoutes 已注册的全部路由，按注册顺序；Handler() 注册之后才有
func (r *Router) RegisteredRoutes() []RouteDecl {
	out := make([]RouteDecl, 0, len(r.specs))
	for _, s := range r.specs {
		out = append(out, RouteDecl{Method: s.method, Path: specPath(s.path), Permission: string(s.perm), Audited: s.audited})
	}
	return out
}

// specPath 路由模式在规格里的路径：Go 的 {$}（只认带斜杠的那一个路径）在规格里就是以 / 结尾的路径
func specPath(pattern string) string {
	return strings.TrimSuffix(pattern, "{$}")
}
