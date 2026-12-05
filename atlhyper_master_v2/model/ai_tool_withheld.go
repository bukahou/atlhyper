package model

// AIToolWithheldReason 一步工具结果没给出来的原因（稳定取值，页面按它出文案；⛔ 调用方不比较说明文字）
type AIToolWithheldReason string

const (
	AIToolWithheldSensitivity AIToolWithheldReason = "sensitivity" // 档超过这个通道的留存或上限：内容没存（或没交出）
	AIToolWithheldPermission  AIToolWithheldReason = "permission"  // 读回时当前权限不够（只在读回时算，不存）
	AIToolWithheldExpired     AIToolWithheldReason = "expired"     // 过了保留期，原文已清
)

// AIToolWithheld 一步工具结果没给出来的说明（对话消息、调查步骤共用；ai/toolbase 的 Withheld 就是它）
type AIToolWithheld struct {
	Reason AIToolWithheldReason `json:"reason"`
	// Label 用法的稳定键（container_logs、configmap_data、logs、traces、workload_object、code）；形状档为空串
	Label string `json:"label"`
	// Permission reason = permission 时：要的权限
	Permission string `json:"permission,omitempty"`
	// RetentionDays reason = expired 时：保留了几天
	RetentionDays int `json:"retentionDays,omitempty"`
}
