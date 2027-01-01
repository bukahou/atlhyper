package model

// AIToolWithheldReason 一步工具结果没给出来的原因（稳定取值，页面按它出文案；⛔ 调用方不比较说明文字）
type AIToolWithheldReason string

const (
	// AIToolWithheldCeiling 这类数据不交给 AI：档超过这个通道的上限，工具没有执行
	AIToolWithheldCeiling AIToolWithheldReason = "ceiling"
	// AIToolWithheldSensitivity 正文不保存：AI 当时读到了，库里只留占位（容器日志；以及通道还放行凭据档时存下的旧记录）
	AIToolWithheldSensitivity AIToolWithheldReason = "sensitivity"
	AIToolWithheldPermission  AIToolWithheldReason = "permission" // 读回时当前权限不够（只在读回时算，不存）
	AIToolWithheldExpired     AIToolWithheldReason = "expired"    // 过了保留期，原文已清
)

// AIToolWithheld 一步工具结果没给出来的说明（对话消息、调查步骤共用；investigate/ai/toolbase 的 Withheld 就是它）
type AIToolWithheld struct {
	Reason AIToolWithheldReason `json:"reason"`
	// Label 用法的稳定键（container_logs、configmap_data、logs、traces、workload_object、code）；形状档为空串
	Label string `json:"label"`
	// Permission reason = permission 时：要的权限
	Permission string `json:"permission,omitempty"`
	// RetentionDays reason = expired 时：保留了几天
	RetentionDays int `json:"retentionDays,omitempty"`
	// ViewAt reason = ceiling 时：人到资源页上哪个对象去看（有没有权限由那一页自己判断）；没有对象时不给
	ViewAt *AIToolViewAt `json:"viewAt,omitempty"`
}

// AIToolViewAt 资源页上的一个对象：Kind 是小写的 K8s 类型（pod、configmap），集群级对象 Namespace 为空串
type AIToolViewAt struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}
