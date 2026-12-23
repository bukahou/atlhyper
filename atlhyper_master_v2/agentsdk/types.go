// atlhyper_master_v2/agentsdk/types.go
// Agent 通信协议类型定义
package agentsdk

import (
	"AtlHyper/model_v3/agentproto"
)

// HeartbeatResponse 心跳响应
type HeartbeatResponse struct {
	Status string `json:"status"`
}

// CommandResponse 取指令的响应（两端共用同一个定义）
type CommandResponse = agentproto.CommandResponse

// ResultResponse 执行结果响应
type ResultResponse struct {
	Status string `json:"status"`
}

// ErrorResponse 错误响应
type ErrorResponse struct {
	Error string `json:"error"`
}
