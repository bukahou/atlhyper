package main

// noUIRoutes 不需要界面的路由（方法 + 路径 → 原因），对账时不算「后端有、前端没调用」。
// 只放本来就不该由页面调用的；页面该调而没调的留在差集里。路由下线时一并删掉（留着会列进 noUIStale）。
//
// Agent 通道、自身剖析各自是独立的 HTTP 服务，MCP 地址与授权的几处是外部程序直接来调的（api/gateway/program_door.go），都不在网关路由表里，这里不用列
var noUIRoutes = map[string]string{
	"GET /health": "存活 / 就绪探针，由 kubelet 调用",
	"GET /api/v2/auth/federation/{provider}/callback": "外部登录那边完成后把浏览器直接跳回这个地址，页面不调用",
	"POST /api/v2/plans":                              "手动建方案只开接口、界面不加入口（规格 createPlan 的说明）",
	"GET /api/v2/plans/{id}":                          "按编号取一个方案，只开接口（给 API 客户端），界面按事件列方案",
}
