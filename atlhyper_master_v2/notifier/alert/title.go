package alert

import "AtlHyper/atlhyper_master_v2/aiops"

// 送达记录的标题代码：界面按代码与参数写成各自语言的句子（Title 原文只用于发出去的消息）
const (
	TitleIncidentRisk     = "incident_risk"     // {type} {target}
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
		if a.Details[DetailProbeCheck] != "" { // 自带检测（外部探测）开立的事件：按域名写
			return probeTitle(a)
		}
		return TitleIncidentRisk, incidentTitleParams(a.Labels[LabelSubject])
	case SourceHeartbeat:
		return TitleAgentOffline, map[string]string{"cluster": a.ClusterID}
	case SourceProbe:
		return probeTitle(a)
	case SourceK8sEvent:
		resource := a.Details[DetailEventName]
		if ns := a.Labels[LabelNamespace]; ns != "" {
			resource = ns + "/" + resource
		}
		return TitleK8sEvent, map[string]string{"kind": a.Details[DetailEventKind], "resource": resource, "reason": a.Details[DetailEventReason]}
	}
	return "", map[string]string{}
}

// probeTitle 外部探测两项的标题：哪一项、哪个域名
func probeTitle(a Alert) (string, map[string]string) {
	host := a.Details[DetailProbeHost]
	if a.Details[DetailProbeCheck] == ProbeCheckCertExpiring {
		return TitleCertExpiring, map[string]string{"host": host}
	}
	return TitleProbeUnreachable, map[string]string{"host": host}
}

// incidentTitleParams 事件标题的参数：主体的类型（页面按类型写成话）与「命名空间/名字」（集群级的只有名字）
func incidentTitleParams(subject string) map[string]string {
	namespace, entityType, name := aiops.SplitEntityKey(subject)
	target := name
	if namespace != "" {
		target = namespace + "/" + name
	}
	return map[string]string{"type": entityType, "target": target}
}

// UpgradeTitleParams 读出送达记录时补齐旧写法的参数：改版前的事件标题只存了主体键，拆成类型与对象；其余原样
func UpgradeTitleParams(code string, params map[string]string) map[string]string {
	if code == TitleIncidentRisk && params["type"] == "" && params["subject"] != "" {
		return incidentTitleParams(params["subject"])
	}
	return params
}
