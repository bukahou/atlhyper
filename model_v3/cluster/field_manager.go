package cluster

import "time"

// FieldManager 对象 metadata.managedFields 里的一个管理者：谁（客户端写的 fieldManager）、怎么改的（Apply / Update）、
// 改的是不是子资源（scale 等），以及它最后一次改动自己管的字段的时刻（API Server 记，秒精度）。
// 只带 Master 判「这次变更是谁做的」要用的这几项；status 子资源的不报（只有控制器写状态）
type FieldManager struct {
	Manager     string     `json:"manager"`
	Operation   string     `json:"operation,omitempty"`
	Subresource string     `json:"subresource,omitempty"`
	Time        *time.Time `json:"time,omitempty"`
	// Fields 它管着的字段里会被方案改的那几种（写法见 field_owner.go）：只有工作负载报，别的字段不报；旧版 Agent 不报
	Fields []string `json:"fields,omitempty"`
}
