// route_register.go 登记一条路由的几种写法：要不要主体、要什么权限、审不审计、限不限频。

package gateway

import (
	"net/http"

	"AtlHyper/atlhyper_master/self/telemetry"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
)

// routeSpec 一条路由声明：同一路径的不同方法各自声明权限与是否审计。
// routes_test.go 遍历全部声明，守住「写方法不挂 0 级权限」「2 级以上的写一律审计」等规则。
type routeSpec struct {
	method string
	path   string
	perm   perm // 空 = 无需主体，或只要登录（signedIn）
	// signedIn 要登录、不看等级：只碰本人自己的账号
	signedIn bool
	audited  bool
	// credentials 请求体里可能是误填的口令：审计不记内容
	credentials bool
	// 审计记录里的动作与对象名（规格的 AuditActionName / AuditResourceName 枚举与之核对，界面按它翻译）
	auditAction, auditResource string
	// agentQuery 处理时会经指令通道向 Agent 现查：另按调用者限频（agentQueryRatePerMinute）
	agentQuery bool
}

// ================================================================
// 路由注册辅助函数
// 审计中间件包装在权限检查之外：无论成功或权限不足，都会记录；没登录的人被拒的来得太多时合起来记（middleware/audit_refused_guests.go）。
// 登录类的（不登录就能来、按登录的限次）限次又在审计之外：放进来的每一次都记，被挡掉的不记 —— 一次写一行库的话，挡了等于没挡
// ================================================================

// open 注册无需主体的路由
func (r *Router) open(method, path string, h http.HandlerFunc) {
	r.handle(routeSpec{method: method, path: path}, h)
}

// openAudited 注册无需主体、需要审计、按登录的限次的路由（第三方回跳）
func (r *Router) openAudited(method, path, action, resource string, h http.HandlerFunc) {
	r.handle(routeSpec{method: method, path: path, audited: true, auditAction: action, auditResource: resource},
		loginLimited(r.audits.Record(middleware.AuditConfig{Action: action, Resource: resource})(h)))
}

// openCredentials 注册无需主体、交口令或设定码、按登录的限次的路由：审计不记请求体；另外只收本站页面（与不是浏览器的客户端）发来的，
// 别的网站替人登录不了
func (r *Router) openCredentials(method, path, action, resource string, h http.HandlerFunc) {
	sameSite := http.NewCrossOriginProtection().Handler(h).ServeHTTP
	r.handle(routeSpec{method: method, path: path, audited: true, credentials: true, auditAction: action, auditResource: resource},
		loginLimited(r.audits.Record(middleware.AuditConfig{Action: action, Resource: resource, Credentials: true})(sameSite)))
}

// openMailCode 注册无需主体、往填的邮箱寄验证码的路由：同 openCredentials 一样按登录的限次、只收本站页面发来的，不审计 ——
// 它不改动什么，而写得出是谁就看得出这个邮箱在不在名单里；寄成没有另有记录（auth/accountmail）
func (r *Router) openMailCode(path string, h http.HandlerFunc) {
	r.handle(routeSpec{method: mPost, path: path}, loginLimited(http.NewCrossOriginProtection().Handler(h).ServeHTTP))
}

// routeOwnAccount 注册只碰本人自己的账号的路由：要登录、不看等级；按登录的限次，审计不记请求体
func (r *Router) routeOwnAccount(method, path, action, resource string, h http.HandlerFunc) {
	r.handle(routeSpec{method: method, path: path, signedIn: true, audited: true, credentials: true, auditAction: action, auditResource: resource},
		r.audits.Record(middleware.AuditConfig{Action: action, Resource: resource, Credentials: true, NeedsLogin: true})(middleware.RequireSignedIn(loginLimited(h))))
}

// routeOwnProgram 注册允许、拒绝、断开本人的外部程序：要登录、不看等级；审计不记请求体（里面是一次性的凭证），
// 另外只收本站页面（与不是浏览器的客户端）发来的
func (r *Router) routeOwnProgram(method, path, action string, h http.HandlerFunc) {
	r.routeOwnAction(method, path, action, "program", h)
}

// routeOwnAction 注册对本人自己的东西做一件要审计的事：同 routeOwnProgram，对象由调用方给
func (r *Router) routeOwnAction(method, path, action, resource string, h http.HandlerFunc) {
	sameSite := http.NewCrossOriginProtection().Handler(middleware.RequireSignedIn(h)).ServeHTTP
	r.handle(routeSpec{method: method, path: path, signedIn: true, audited: true, credentials: true, auditAction: action, auditResource: resource},
		r.audits.Record(middleware.AuditConfig{Action: action, Resource: resource, Credentials: true, NeedsLogin: true})(sameSite))
}

// routeOwn 注册只碰本人自己的账号、不改动什么的路由：要登录、不看等级，不审计；只收本站页面发来的
func (r *Router) routeOwn(method, path string, h http.HandlerFunc) {
	r.handle(routeSpec{method: method, path: path, signedIn: true}, http.NewCrossOriginProtection().Handler(middleware.RequireSignedIn(h)).ServeHTTP)
}

// routeAuditedOnDemand 注册需要权限、只在处理函数要求时才记审计的读路由（私有仓库的代码，见 middleware.KeepAuditRecord）
// 顺序: Audit -> RequirePermission -> Handler（权限不够时处理函数没跑，不留记录）
func (r *Router) routeAuditedOnDemand(method string, p perm, path, action, resource string, h http.HandlerFunc) {
	r.handle(routeSpec{method: method, path: path, perm: p, audited: true, auditAction: action, auditResource: resource},
		r.audits.Record(middleware.AuditConfig{Action: action, Resource: resource, OnDemand: true})(middleware.RequirePermission(p, h)))
}

// openAuditedOnDemand 注册无需主体、只在处理函数要求时才记审计的路由（见 middleware.KeepAuditRecord）
func (r *Router) openAuditedOnDemand(method, path, action, resource string, h http.HandlerFunc) {
	r.handle(routeSpec{method: method, path: path, audited: true, auditAction: action, auditResource: resource},
		r.audits.Record(middleware.AuditConfig{Action: action, Resource: resource, OnDemand: true})(h))
}

// route 注册需要权限的路由
func (r *Router) route(method string, p perm, path string, h http.HandlerFunc) {
	r.handle(routeSpec{method: method, path: path, perm: p}, middleware.RequirePermission(p, h))
}

// agentQueryRatePerMinute 会向 Agent 现查的接口每个调用者（登录的人按用户、访客按地址）每分钟合计多少次。
// Agent 一个话题一次只做一条，这些接口不论访客与否每一次都可能是一条新指令；
// 一个页面一次取数约 10 个这类请求，按一两秒一个页面点也够用（全站按地址的上限见 RateLimitPerMinute）
const agentQueryRatePerMinute = 240

// agentRoute 注册需要权限、处理时会向 Agent 现查的路由：先按调用者限频，再查权限
func (r *Router) agentRoute(method string, p perm, path string, h http.HandlerFunc) {
	limited := r.agentLimit(middleware.RequirePermission(p, h))
	r.handle(routeSpec{method: method, path: path, perm: p, agentQuery: true}, limited.ServeHTTP)
}

// routeAudited 注册需要权限且审计的路由
// 顺序: Audit -> RequirePermission -> Handler
func (r *Router) routeAudited(method string, p perm, path, action, resource string, h http.HandlerFunc) {
	r.handle(routeSpec{method: method, path: path, perm: p, audited: true, auditAction: action, auditResource: resource},
		r.audits.Record(middleware.AuditConfig{Action: action, Resource: resource, NeedsLogin: true})(middleware.RequirePermission(p, h)))
}

// agentRouteAudited 注册需要权限、审计、处理时会向 Agent 现查的路由：先按调用者限频
func (r *Router) agentRouteAudited(method string, p perm, path, action, resource string, h http.HandlerFunc) {
	audited := r.audits.Record(middleware.AuditConfig{Action: action, Resource: resource, NeedsLogin: true})(middleware.RequirePermission(p, h))
	r.handle(routeSpec{method: method, path: path, perm: p, agentQuery: true, audited: true, auditAction: action, auditResource: resource}, r.agentLimit(audited).ServeHTTP)
}

// handle 以「方法 路径」模式注册（Go 1.22 起的 ServeMux 语法），并登记路由声明
func (r *Router) handle(spec routeSpec, h http.HandlerFunc) {
	r.specs = append(r.specs, spec)
	r.mux.HandleFunc(spec.method+" "+spec.path, telemetry.Route(spec.path, h))
}
