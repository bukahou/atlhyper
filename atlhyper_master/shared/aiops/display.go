// 给人读的说法：对象、指标、关系、风险等级。事件上下文、AI 工具结果与信号文本都按这一份写，
// 读的人（与把它写进正文的模型）看到的是「节点 node-1」「容器异常」「运行在」，不是实体键与代码名
package aiops

import (
	"AtlHyper/atlhyper_master/shared/wording"
)

// IsKnownEntityType 实体键里的类型是不是 AtlHyper 认得的那几种（K8s 内置的工作负载、配置与 AtlHyper 自己的对象）；
// 不是的多半是自定义资源
func IsKnownEntityType(entityType string) bool {
	_, ok := wording.Of(wording.Default).Words.EntityTypes[entityType]
	return ok
}

// DescribeEntity 实体键 → 「类型 命名空间/名字」（节点等集群级对象不带命名空间）；不是实体键时原样返回
func DescribeEntity(entityKey string) string {
	return DescribeEntityIn(wording.Of(wording.Default), entityKey)
}

// DescribeEntityIn 同 DescribeEntity，用一种语言写
func DescribeEntityIn(c *wording.Copy, entityKey string) string {
	ns, typ, name := SplitEntityKey(entityKey)
	if typ == "" {
		return entityKey
	}
	label, ok := c.Words.EntityTypes[typ]
	if !ok {
		label = typ
	}
	if typ == logsType { // 整个集群只有一份，名字（global）没有意义
		return label
	}
	if typ == EntityMiddleware {
		if id := MiddlewareID(ns, name); id != "" {
			return NewMiddlewareTrouble(id).Label
		}
	}
	if ns == "" {
		return label + " " + name
	}
	return label + " " + ns + "/" + name
}

// logsType 集群错误日志在实体键里的类型
const logsType = "logs"

// IsClusterLogs 主体是不是整个集群的错误日志
func IsClusterLogs(subjectKey string) bool {
	_, typ, _ := SplitEntityKey(subjectKey)
	return typ == logsType
}

// edgeLabel 依赖图里边的叫法（A 运行在 B、A 调用 B ……）
var edgeLabel = map[string]string{
	"runs_on":   "运行在",
	"calls":     "调用",
	"selects":   "选中",
	"routes_to": "转发到",
	"logs_from": "日志来自",
}

// EdgeLabel 边的叫法；没登记的原样返回
func EdgeLabel(edge string) string {
	if l, ok := edgeLabel[edge]; ok {
		return l
	}
	return edge
}

// riskLevelLabel 风险等级的叫法（RiskLevel 的取值）
var riskLevelLabel = map[string]string{
	"healthy":  "健康",
	"low":      "低",
	"medium":   "中",
	"warning":  "偏高",
	"high":     "高",
	"critical": "严重",
}

// RiskLevelLabel 风险等级的叫法；没登记的原样返回
func RiskLevelLabel(level string) string {
	if l, ok := riskLevelLabel[level]; ok {
		return l
	}
	return level
}

// DirectionLabel 因果树里的方向：上游（可能是源头）/ 下游（受影响的）
func DirectionLabel(direction string) string {
	switch direction {
	case "upstream":
		return "上游"
	case "downstream":
		return "下游"
	}
	return direction
}

// incidentStateLabel 事件状态的叫法（与事件页一致）
var incidentStateLabel = map[string]string{
	string(StateWarning):  "进行中（预警）",
	string(StateIncident): "进行中",
	string(StateRecovery): "恢复观察中",
	string(StateStable):   "已恢复",
	string(StateHealthy):  "已恢复",
}

// IncidentStateLabel 事件状态的叫法；没登记的原样返回
func IncidentStateLabel(state string) string {
	if l, ok := incidentStateLabel[state]; ok {
		return l
	}
	return state
}

// severityLabel 严重度的叫法
var severityLabel = map[string]string{"critical": "严重", "high": "高", "medium": "中", "low": "低"}

// SeverityLabel 严重度的叫法；没登记的原样返回
func SeverityLabel(severity string) string {
	if l, ok := severityLabel[severity]; ok {
		return l
	}
	return severity
}

// memberRoleLabel 事件成员的角色
var memberRoleLabel = map[string]string{"root_cause": "根因", "affected": "受影响"}

// MemberRoleLabel 事件成员角色的叫法；没登记的原样返回
func MemberRoleLabel(role string) string {
	if l, ok := memberRoleLabel[role]; ok {
		return l
	}
	return role
}
