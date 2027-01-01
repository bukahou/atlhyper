// atlhyper_master_v2/model/command.go
// 指令相关请求/响应模型
package model

import "AtlHyper/model_v3/command"

// CreateCommandRequest 创建指令请求
type CreateCommandRequest struct {
	ClusterID       string                 `json:"clusterId"`
	Action          string                 `json:"action"` // scale / restart / delete_pod / exec ...
	TargetKind      string                 `json:"targetKind,omitempty"`
	TargetNamespace string                 `json:"targetNamespace,omitempty"`
	TargetName      string                 `json:"targetName,omitempty"`
	Params          map[string]interface{} `json:"params,omitempty"`
	Source          string                 `json:"source,omitempty"` // web / ai
	// UserID 下发者（已认证的 Web 用户，由网关从身份里取，⛔ 不从请求体读）；0 = 系统 / AI
	UserID int64 `json:"-"`
	// CommandID 调用方先定好的指令编号（如方案要先把编号记进步骤再入队）；空 = 自动生成。只供内部调用，⛔ 不从请求体读
	CommandID string `json:"-"`
	// Issuer 随指令带给 Agent 的下发者说明（如 plan:<编号>）；空 = 按 UserID / Source。只供内部调用
	Issuer string `json:"-"`
	// HistorySource 指令历史里记的来源（谁发起的）；空 = Source。Source 定下发通道与来源核对（写操作只开放给 web），
	// 3 档里 AtlHyper 自己执行的方案走 web 通道、历史记 ai，与它那条来源为 ai 的审计对得上。只供内部调用
	HistorySource string `json:"-"`
	// Expect 写指令期望改的对象（方案下发时按核对过的快照填），Agent 写之前比对；空 = 不核对。只供内部调用，⛔ 不从请求体读
	Expect *command.TargetExpect `json:"-"`
}

// CreateCommandResponse 创建指令响应
type CreateCommandResponse struct {
	CommandID string `json:"commandId"`
	Status    string `json:"status"`
}
