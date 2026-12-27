// atlhyper_master_v2/notifier/alert/fingerprint.go
// 指纹：同一个问题始终得到同一个值，去重、恢复通知、重复提醒都以它为准
package alert

// IncidentFingerprint 事件告警的指纹：一个事件一条告警
func IncidentFingerprint(incidentID string) string {
	return string(SourceIncident) + ":" + incidentID
}

// CoGroupFingerprint 同一时刻一起出问题的一组合成的那一条告警的指纹：一组一条（按代表的事件号）
func CoGroupFingerprint(representativeID string) string {
	return string(SourceIncident) + ":cogroup:" + representativeID
}

// HeartbeatFingerprint Agent 心跳告警的指纹：一个集群一条
func HeartbeatFingerprint(clusterID string) string {
	return string(SourceHeartbeat) + ":" + clusterID
}

// ClockFingerprint 时钟与主控差得多的告警的指纹：一个集群一条
func ClockFingerprint(clusterID string) string {
	return string(SourceTelemetry) + ":clock:" + clusterID
}

// NodeClockFingerprint 一台节点的时钟与别的机器差得多的告警的指纹：一台一条
func NodeClockFingerprint(clusterID, node string) string {
	return string(SourceTelemetry) + ":clock:" + clusterID + ":" + node
}

// NodeAgentFingerprint 一台节点上的 Agent 断了的告警的指纹：一台一条；node 为空是全部节点都断了的那一条
func NodeAgentFingerprint(clusterID, node string) string {
	return string(SourceTelemetry) + ":agent:" + clusterID + ":" + node
}

// SamplingFingerprint 链路只剩平时几成的告警的指纹：一个集群一条
func SamplingFingerprint(clusterID string) string {
	return string(SourceTelemetry) + ":sampling:" + clusterID
}

// TelemetryGapFingerprint 监控数据断了的告警的指纹：一个集群一条
func TelemetryGapFingerprint(clusterID string) string {
	return string(SourceTelemetry) + ":" + clusterID
}

// K8sEventFingerprint K8s Warning 事件告警的指纹：同一资源的同一 Reason 一条
func K8sEventFingerprint(clusterID, kind, namespace, name, reason string) string {
	return string(SourceK8sEvent) + ":" + clusterID + ":" + kind + "/" + namespace + "/" + name + ":" + reason
}
