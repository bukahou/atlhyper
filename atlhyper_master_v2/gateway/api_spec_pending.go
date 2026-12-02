package gateway

// specPending 还没补进接口规格的路由（方法 + 路径 → 原因）。只减不增：见 TestAPISpec_RoutesInSpec
var specPending = map[string]string{
	"DELETE /api/v2/ai/conversations/":              "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
	"DELETE /api/v2/ai/providers/":                  "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
	"GET /api/v2/ai/budgets":                        "待补",
	"GET /api/v2/ai/conversations":                  "待补",
	"GET /api/v2/ai/conversations/":                 "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
	"GET /api/v2/ai/providers":                      "待补",
	"GET /api/v2/ai/providers/":                     "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
	"GET /api/v2/ai/settings":                       "待补",
	"GET /api/v2/commands/":                         "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
	"GET /api/v2/node-metrics/":                     "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
	"GET /api/v2/observe/metrics/nodes/":            "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
	"GET /api/v2/observe/traces/":                   "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
	"GET /api/v2/observe/traces/services/":          "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
	"GET /health":                                   "存活探针，不是业务接口",
	"PATCH /api/v2/ai/providers/":                   "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
	"POST /api/v2/ai/chat":                          "流式响应（SSE），规格描述不了逐块的格式；块的结构见 ai.ChatChunk",
	"POST /api/v2/ai/conversations":                 "待补",
	"POST /api/v2/ai/providers":                     "待补",
	"POST /api/v2/aiops/ai/analyze":                 "待补",
	"PUT /api/v2/ai/budgets/":                       "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
	"PUT /api/v2/ai/providers/":                     "前缀分发的旧写法（参数在处理函数里切路径），要先改成 {参数} 路由才能写进规格",
}
