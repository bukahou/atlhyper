// atlhyper_master_v2/notifier/routing/sources.go
// 各来源会发哪几档严重度、此刻允不允许通知。管道分发与通知设置的「现在会通知什么」共用
package routing

import (
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

// SourceSeverities 一个来源与它发得出的严重度，从重到轻
type SourceSeverities struct {
	Source     alert.Source
	Severities []alert.Severity
}

// LiveSources 现在还会产生告警的来源，常见的在前。外部探测改为开事件后不再单独产生，不在里面
func LiveSources() []SourceSeverities {
	return []SourceSeverities{
		{alert.SourceIncident, []alert.Severity{alert.SeverityCritical, alert.SeverityHigh, alert.SeverityMedium, alert.SeverityLow}},
		{alert.SourceHeartbeat, []alert.Severity{alert.HeartbeatSeverity}},
		{alert.SourceTelemetry, []alert.Severity{alert.TelemetryGapSeverity, alert.TelemetryNoteSeverity}},
		{alert.SourceK8sEvent, []alert.Severity{alert.K8sEventSeverity}},
	}
}

// SourceEnabled 这个来源的告警此刻是否允许通知。事件与旧的 K8s 事件告警各有开关；心跳与监控数据断了没有开关
func SourceEnabled(policy *database.NotifyPolicy, source alert.Source) bool {
	switch source {
	case alert.SourceIncident:
		return policy.IncidentAlertsEnabled
	case alert.SourceK8sEvent:
		return policy.K8sEventAlertsEnabled
	default:
		return true
	}
}
