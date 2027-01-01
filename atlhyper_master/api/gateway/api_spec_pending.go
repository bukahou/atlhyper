package gateway

// specPending 还没补进接口规格的路由（方法 + 路径 → 原因）。只减不增：见 TestAPISpec_RoutesInSpec
var specPending = map[string]string{
	"GET /health":          "存活探针，不是业务接口",
	"POST /api/v2/ai/chat": "流式响应（SSE），规格描述不了逐块的格式；块的结构见 ai.ChatChunk",
}
