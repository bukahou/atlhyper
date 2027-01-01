// Operations API Handler
// 便捷操作接口，封装 CommandService
package k8s

import (
	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"encoding/json"
	"net/http"

	"AtlHyper/atlhyper_master/api/service"
)

// OpsHandler 操作 Handler
type OpsHandler struct {
	svc  service.Ops
	pods PodReader // 可选：日志弹窗的容器清单与默认容器；nil 时交给 Agent 现场决定
}

// commandAccepted 写操作已下发（指令入队，由 Agent 稍后执行）；界面按 commandId 等指令到终态，再说成功或失败的原因
type commandAccepted struct {
	Message   string `json:"message"`
	CommandID string `json:"commandId"`
	Status    string `json:"status"`
}

// NewOpsHandler 创建 OpsHandler
func NewOpsHandler(svc service.Ops, pods PodReader) *OpsHandler {
	return &OpsHandler{svc: svc, pods: pods}
}

// opsMaxBody 写操作与读类操作的请求体上限（都只有几个短字段）
const opsMaxBody = 16 << 10

// decodeOpsRequest 读操作接口的请求体：先限大小，只认结构体里有的字段（拼错或多出的字段不当成没给，直接 400）。
// 失败时已写好响应，返回 false
func decodeOpsRequest(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, opsMaxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求参数无效")
		return false
	}
	return true
}

// opsReadResponse 读类操作的响应
type opsReadResponse[T any] struct {
	Message string `json:"message"`
	Data    T      `json:"data"`
}

// operatorID 当前操作者（已认证用户）的 ID；访客为 0（这些接口要 2 级权限，正常走不到）
func operatorID(r *http.Request) int64 {
	id, _ := middleware.GetUserID(r.Context())
	return id
}
