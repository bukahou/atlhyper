package model

// AuditTargetName 审计「对象」一栏给人看的名字（对象只记了编号的那几类：告警条件、事件）
type AuditTargetName struct {
	// Name 告警条件的名字、事件主体的「命名空间/名字」（集群级对象只有名字），或方案的标题
	Name string `json:"name"`
	// SubjectType 事件主体的类型（deployment / node 等，与事件列表同一套）；告警条件、方案为空串
	SubjectType string `json:"subjectType"`
}
