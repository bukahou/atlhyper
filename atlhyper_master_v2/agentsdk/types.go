// atlhyper_master_v2/agentsdk/types.go
// Agent 通信协议类型定义
// 使用 model_v3/command（camelCase JSON tag），与 Agent V2 保持一致
package agentsdk

import (
	"AtlHyper/model_v3/command"
)

// HeartbeatResponse 心跳响应
type HeartbeatResponse struct {
	Status string `json:"status"`
}

// CommandResponse 指令响应
type CommandResponse struct {
	HasCommand bool             `json:"hasCommand"`
	Command    *command.Command `json:"command,omitempty"`
}

// ResultResponse 执行结果响应
type ResultResponse struct {
	Status string `json:"status"`
}

// ErrorResponse 错误响应
type ErrorResponse struct {
	Error string `json:"error"`
}
