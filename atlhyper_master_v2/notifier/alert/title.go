package alert

import (
	"strings"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 送达记录的标题代码：界面按代码与参数写成各自语言的句子（Title 原文只用于发出去的消息）
const (
	TitleIncidentRisk = "incident_risk" // {type} {target}（说不出是什么问题时）
	// TitleIncidentProblem {type} {target} {signal} {cause}：signal 是主证据的信号类型，cause 是原因码（可为空）
	TitleIncidentProblem = "incident_problem"
	// TitleIncidentCondition {type} {target} {condition}：告警条件开立 / 推进的事件，condition 是条件名
	TitleIncidentCondition = "incident_condition"
	TitleAgentOffline      = "agent_offline"             // {cluster}
	TitleTelemetryGap      = "telemetry_gap"             // {cluster}
	TitleClockOff          = "clock_off"                 // {cluster}
	TitleNodeClockOff      = "node_clock_off"            // {cluster} {node}
	TitleNodeAgentGone     = "node_agent_gone"           // {cluster} {node}
	TitleNodeAgentsGone    = "node_agents_gone"          // {cluster}
	TitleTracesSampled     = "traces_sampled"            // {cluster}
	TitleRequestsFewer     = "requests_fewer"            // {cluster}
	TitleProbeUnreachable  = "probe_unreachable"         // {host}
	TitleCertExpiring      = "cert_expiring"             // {host}
	TitleMachineSilent     = "machine_silent"            // {name, count, all}：count 只有一台时为空，all 为 1 = 外面的机器全都没有声音
	TitleScriptFailed      = "script_failed"             // {machine, script, exitCode}：exitCode 不知道时为空
	TitleScriptLate        = "script_late"               // {machine, script}
	TitleContainerStopped  = "machine_container_stopped" // {machine, container}
	TitleDiskFilling       = "disk_filling"              // {host, mount}
	TitleHardwareFailing   = "hardware_failing"          // {host, part, name, health}：health 是哪一样不对的代号；不记得时后三样为空
	TitleMiddlewareTrouble = "middleware_trouble"        // {system, problem}：problem 是哪一样不对的代号，不记得时为空
	TitleK8sEvent          = "k8s_event"                 // {kind} {resource} {reason}
	// 同一时刻一起出问题的一组合成的那一条：{count} 几起，{targets} 前几个对象（逗号分隔，多于几个时末尾是 …），
	// {objects} 同样几个对象写成「类型|命名空间/名字」（域名没有类型，写成「|域名」，逗号分隔），界面按类型写成各自的语言；条件的另带 {condition}
	TitleCoGroupProbeUnreachable = "cogroup_probe_unreachable"
	TitleCoGroupCertExpiring     = "cogroup_cert_expiring"
	TitleCoGroupCondition        = "cogroup_condition"
	// TitleCoGroupReplicas 同一组副本先后出同样的事合成的那一条：{count} {targets}，{signal} {cause} 同 incident_problem
	TitleCoGroupReplicas = "cogroup_replicas"
	// TitleCoGroupNode 节点不就绪或重启时出的事合成的那一条：{count} {targets} {node}
	TitleCoGroupNode = "cogroup_node"
	// TitleCoGroupPlatform 同上，节点出的是集群底层的事：{count} {targets} {node} {signal} {cause}（后两项同 incident_problem）
	TitleCoGroupPlatform = "cogroup_platform"
	// TitleCoGroupRelease 同一次发布带出的几起合成的那一条：{count} {targets} {app} {revision}
	TitleCoGroupRelease = "cogroup_release"
	// TitleCoGroupTogether 同一分钟一起坏的几处合成的那一条：{count} {targets}，说得出共同点时另带 {shared}（同 IncidentCoGroup.shared 的 kind）{sharedName}
	TitleCoGroupTogether = "cogroup_together"
	// TitleCoGroupEntry 从外面进来都要经过的组件坏了、几个入口一起打不开的那一条：{count} {targets} {type} {target}（那个组件）
	TitleCoGroupEntry = "cogroup_entry"
	// TitleCoGroupDependency 被同一个数据库、外部地址拖坏的几起合成的那一条：{count} {targets} {shared} {sharedName} {how}（CoGroupHow*，说不准为空）
	TitleCoGroupDependency = "cogroup_dependency"
)

// TitleCodes 全部标题代码（与规格的 NotifyTitle.code 一致，测试核对）
var TitleCodes = []string{TitleIncidentRisk, TitleIncidentProblem, TitleIncidentCondition, TitleAgentOffline, TitleTelemetryGap, TitleClockOff, TitleNodeClockOff, TitleNodeAgentGone, TitleNodeAgentsGone, TitleTracesSampled, TitleRequestsFewer, TitleProbeUnreachable, TitleCertExpiring, TitleMachineSilent, TitleScriptFailed, TitleScriptLate, TitleContainerStopped, TitleDiskFilling, TitleHardwareFailing, TitleMiddlewareTrouble, TitleK8sEvent,
	TitleCoGroupProbeUnreachable, TitleCoGroupCertExpiring, TitleCoGroupCondition, TitleCoGroupReplicas, TitleCoGroupNode, TitleCoGroupPlatform, TitleCoGroupRelease, TitleCoGroupTogether, TitleCoGroupEntry, TitleCoGroupDependency}

// TitlePhraseOf 告警的标题代码与参数：按来源与结构化字段取（⛔ 不解析 Title 原文）；认不出的来源给空代码
func TitlePhraseOf(a Alert) (string, map[string]string) {
	switch a.Source {
	case SourceIncident:
		if check := a.Details[DetailCoGroupCheck]; check != "" { // 同一时刻一起出问题的一组合成的那一条
			return coGroupTitle(a, check)
		}
		if name := a.Details[DetailMachine]; name != "" {
			return TitleMachineSilent, map[string]string{"name": name, "count": a.Details[DetailMachineCount], "all": a.Details[DetailMachineAll]}
		}
		if check := a.Details[DetailScriptCheck]; check != "" {
			return scriptTitle(a, check)
		}
		if name := a.Details[DetailStoppedContainer]; name != "" {
			return TitleContainerStopped, map[string]string{"machine": a.Details[DetailStoppedOn], "container": name}
		}
		if mount := a.Details[DetailDiskMount]; mount != "" {
			return TitleDiskFilling, map[string]string{"host": a.Details[DetailDiskHost], "mount": mount}
		}
		if host := a.Details[DetailHardwareHost]; host != "" {
			return TitleHardwareFailing, map[string]string{"host": host, "part": a.Details[DetailHardwarePart], "name": a.Details[DetailHardwareName], "health": a.Details[DetailHardwareProblem]}
		}
		if system := a.Details[DetailMiddleware]; system != "" {
			return TitleMiddlewareTrouble, map[string]string{"system": system, "problem": a.Details[DetailMiddlewareProblem]}
		}
		if a.Details[DetailProbeCheck] != "" { // 自带检测（外部探测）开立的事件：按域名写
			return probeTitle(a)
		}
		params := incidentTitleParams(a.Labels[LabelSubject])
		switch {
		case a.Details[DetailConditionName] != "":
			params["condition"] = a.Details[DetailConditionName]
			return TitleIncidentCondition, params
		case a.Details[DetailProblemSignal] != "":
			params["signal"], params["cause"] = a.Details[DetailProblemSignal], a.Details[DetailProblemReason]
			return TitleIncidentProblem, params
		}
		return TitleIncidentRisk, params
	case SourceHeartbeat:
		return TitleAgentOffline, map[string]string{"cluster": a.ClusterID}
	case SourceTelemetry:
		switch a.Details[DetailProblemSignal] {
		case SignalClockOff:
			return TitleClockOff, map[string]string{"cluster": a.ClusterID}
		case SignalNodeClockOff:
			return TitleNodeClockOff, map[string]string{"cluster": a.ClusterID, "node": incidentTitleParams(a.Labels[LabelSubject])["target"]}
		case SignalNodeAgentGone:
			return TitleNodeAgentGone, map[string]string{"cluster": a.ClusterID, "node": incidentTitleParams(a.Labels[LabelSubject])["target"]}
		case SignalNodeAgentsGone:
			return TitleNodeAgentsGone, map[string]string{"cluster": a.ClusterID}
		case SignalTracesSampled:
			return TitleTracesSampled, map[string]string{"cluster": a.ClusterID}
		case SignalRequestsFewer:
			return TitleRequestsFewer, map[string]string{"cluster": a.ClusterID}
		}
		return TitleTelemetryGap, map[string]string{"cluster": a.ClusterID}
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

// coGroupTitle 一组合成的那一条的标题：哪一项检测、几起、前几个对象
func coGroupTitle(a Alert, check string) (string, map[string]string) {
	params := map[string]string{"count": a.Details[DetailCoGroupSize], "targets": a.Details[DetailCoGroupTargets]}
	if keys := a.Details[DetailCoGroupTargetKeys]; keys != "" { // 加这一项之前落库的没有
		list := strings.Split(keys, ",")
		params["objects"] = titleObjects(list[:min(len(list), titleObjectsMost)])
	}
	switch check {
	case ProbeCheckUnreachable:
		return TitleCoGroupProbeUnreachable, params
	case ProbeCheckCertExpiring:
		return TitleCoGroupCertExpiring, params
	case CoGroupCheckReplicas:
		params["signal"], params["cause"] = a.Details[DetailProblemSignal], a.Details[DetailProblemReason]
		return TitleCoGroupReplicas, params
	case CoGroupCheckNode:
		params["node"] = a.Details[DetailCoGroupNode]
		if signal := a.Details[DetailProblemSignal]; aiops.IsPlatformSignal(signal) {
			params["signal"], params["cause"] = signal, a.Details[DetailProblemReason]
			return TitleCoGroupPlatform, params
		}
		return TitleCoGroupNode, params
	case CoGroupCheckRelease:
		params["app"], params["revision"] = a.Details[DetailCoGroupApp], a.Details[DetailCoGroupRevision]
		return TitleCoGroupRelease, params
	case CoGroupCheckTogether, CoGroupCheckEntry, CoGroupCheckDependency:
		return oneCauseTitle(a, check, params)
	}
	params["condition"] = a.Details[DetailConditionName]
	return TitleCoGroupCondition, params
}

// oneCauseTitle 一个原因弄坏一片的几种
func oneCauseTitle(a Alert, check string, params map[string]string) (string, map[string]string) {
	kind, name := a.Details[DetailCoGroupShared], a.Details[DetailCoGroupSharedName]
	if name == "" {
		return TitleCoGroupTogether, params
	}
	if check == CoGroupCheckEntry {
		params["type"], params["target"] = kind, name
		return TitleCoGroupEntry, params
	}
	params["shared"], params["sharedName"] = kind, name
	if check == CoGroupCheckDependency {
		params["how"] = a.Details[DetailCoGroupHow]
		return TitleCoGroupDependency, params
	}
	return TitleCoGroupTogether, params
}

// titleObjectsMost 送达记录的标题里最多带几个对象
const titleObjectsMost = 5

// titleObjects 几个对象写成「类型|命名空间/名字」，逗号分隔；域名没有类型。实体键怎么拆只有后端一处，界面不自己拆
func titleObjects(keys []string) string {
	objects := make([]string, len(keys))
	for i, key := range keys {
		p := incidentTitleParams(key)
		objects[i] = p["type"] + "|" + p["target"]
	}
	return strings.Join(objects, ",")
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

// NoticeTitleParams 说明在发送记录里的标题参数：事件告警的参数，方案的说明另带改动类型与改的对象
// （同一起事件几份方案的结果才分得开）。不改传入的参数
func NoticeTitleParams(base map[string]string, n Notice) map[string]string {
	out := make(map[string]string, len(base)+2)
	for k, v := range base {
		out[k] = v
	}
	change, target := n.Detail(NoticeDetailPlanChange), n.Detail(NoticeDetailPlanTarget)
	if len(n.Waiting) == 1 { // 几份合成一条的写不下，只写是哪起事件
		change, target = n.Waiting[0].Kind, n.Waiting[0].Target
	}
	if change != "" {
		out["planChange"] = change
	}
	if target != "" {
		out["planTarget"] = incidentTitleParams(target)["target"]
	}
	return out
}
