package alert

// 送达记录的标题代码：界面按代码与参数写成各自语言的句子（Title 原文只用于发出去的消息）
const (
	TitleIncidentRisk     = "incident_risk"     // {subject}
	TitleAgentOffline     = "agent_offline"     // {cluster}
	TitleProbeUnreachable = "probe_unreachable" // {host}
	TitleCertExpiring     = "cert_expiring"     // {host}
	TitleK8sEvent         = "k8s_event"         // {kind} {resource} {reason}
)

// TitleCodes 全部标题代码（与规格的 NotifyTitle.code 一致，测试核对）
var TitleCodes = []string{TitleIncidentRisk, TitleAgentOffline, TitleProbeUnreachable, TitleCertExpiring, TitleK8sEvent}

// TitlePhraseOf 告警的标题代码与参数：按来源与结构化字段取（⛔ 不解析 Title 原文）；认不出的来源给空代码
func TitlePhraseOf(a Alert) (string, map[string]string) {
	switch a.Source {
	case SourceIncident:
		return TitleIncidentRisk, map[string]string{"subject": a.Labels[LabelSubject]}
	case SourceHeartbeat:
		return TitleAgentOffline, map[string]string{"cluster": a.ClusterID}
	case SourceProbe:
		host := a.Details[DetailProbeHost]
		if a.Details[DetailProbeCheck] == ProbeCheckCertExpiring {
			return TitleCertExpiring, map[string]string{"host": host}
		}
		return TitleProbeUnreachable, map[string]string{"host": host}
	case SourceK8sEvent:
		resource := a.Details[DetailEventName]
		if ns := a.Labels[LabelNamespace]; ns != "" {
			resource = ns + "/" + resource
		}
		return TitleK8sEvent, map[string]string{"kind": a.Details[DetailEventKind], "resource": resource, "reason": a.Details[DetailEventReason]}
	}
	return "", map[string]string{}
}
