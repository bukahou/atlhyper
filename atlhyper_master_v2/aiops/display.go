// atlhyper_master_v2/aiops/display.go
// 给人读的说法：对象、指标、关系、风险等级。事件上下文、AI 工具结果与信号文本都按这一份写，
// 读的人（与把它写进正文的模型）看到的是「节点 node-1」「容器异常」「运行在」，不是实体键与代码名
package aiops

import (
	"strings"

	"AtlHyper/atlhyper_master_v2/wording"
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
	if kind, one, ok := strings.Cut(name, "/"); ok && typ == EntityMiddleware { // 名字是「种类/名字」
		return NewMiddlewareTrouble(kind + "/" + ns + "/" + one).Label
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

// metricLabel 统计指标的叫法（确定性异常的类别在 signalCategory）
var metricLabel = map[string]string{
	"cpu_usage":              "CPU 使用率",
	"memory_usage":           "内存使用率",
	"disk_usage":             "磁盘使用率",
	"psi_cpu":                "CPU 压力（PSI）",
	"psi_memory":             "内存压力（PSI）",
	"psi_io":                 "IO 压力（PSI）",
	"error_rate":             "入口错误率",
	"avg_latency":            "入口平均延迟",
	"request_rate":           "入口请求量",
	"apm_error_rate":         "错误率",
	"apm_p99_latency":        "P99 延迟（毫秒）",
	"apm_rps":                "每秒请求数",
	"log_error_count":        "错误日志条数",
	"log_warn_count":         "警告日志条数",
	"restart_count":          "重启次数",
	"is_running":             "是否在运行",
	"not_ready_containers":   "没就绪的容器数",
	"max_container_restarts": "容器重启次数（最多的那个容器）",
	"runtime_goroutines":     "协程数",
	"runtime_heap_bytes":     "堆内存（字节）",
	MetricDBPoolSaturated:    "数据库连接池占满",
}

// MetricLabel 指标的叫法；没登记的原样返回
func MetricLabel(name string) string {
	if l, ok := metricLabel[name]; ok {
		return l
	}
	if l, ok := signalCategory[name]; ok {
		return l
	}
	return name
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

// riskLevelLabel 风险等级的叫法（RiskLevel 与 ClusterRiskLevel 的取值）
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

// timelineLabel 事件时间线条目类型的叫法
var timelineLabel = map[string]string{
	TimelineAnomalyDetected:      "发现异常",
	TimelineStateChange:          "状态变化",
	TimelineMetricSpike:          "指标突增",
	TimelineRootCauseIdentified:  "认出根因",
	TimelineRecoveryStarted:      "开始恢复",
	TimelineRecurrence:           "复发",
	TimelineSeverityRaised:       "严重度升高",
	TimelineClaimed:              "有人认领",
	TimelineHandedOff:            "转交",
	TimelineReleased:             "放手",
	TimelineConditionMatched:     "告警条件命中",
	TimelineInvestigationSkipped: "复发没有重新自动调查",
	TimelineFollowedBy:           "另开了一起",
	TimelineExpectedOverdue:      "计划内的中断转成正常故障",
	TimelineInvestigationFailed:  "调查没有完成",
}

// TimelineLabel 时间线条目类型的叫法；没登记的原样返回
func TimelineLabel(eventType string) string {
	if l, ok := timelineLabel[eventType]; ok {
		return l
	}
	return eventType
}
