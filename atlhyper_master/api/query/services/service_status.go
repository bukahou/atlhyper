package services

import (
	"slices"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// ServiceStatus 服务的状态：中风险及以上时，自己有异常信号的按最要紧的那一种写（model.ServiceFailing 起的三种），
// 只有传播来的风险是 affected；没有风险数据为 unknown
func ServiceStatus(risk *aiops.EntityRisk) model.ViewStatus {
	if risk == nil {
		return model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}
	}
	var tone model.Tone
	switch risk.RiskLevel {
	case "critical", "high":
		tone = model.ToneCrit
	case "medium":
		tone = model.ToneWarn
	default:
		return model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}
	}
	switch {
	case len(risk.Signals) == 0:
		return model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceAffected}
	case hasSignal(risk, aiops.SignalAPMErrors):
		return model.ViewStatus{Tone: tone, Code: model.ServiceFailing}
	case hasSignal(risk, aiops.SignalAPMLatency):
		return model.ViewStatus{Tone: tone, Code: model.ServiceSlow}
	}
	return model.ViewStatus{Tone: tone, Code: model.ServiceAbnormal}
}

// hasSignal 推高它自己风险的信号里有没有这一种（incident.SignalOf）
func hasSignal(risk *aiops.EntityRisk, kind string) bool {
	return risk != nil && slices.ContainsFunc(risk.Signals, func(s aiops.RiskSignal) bool { return incident.SignalOf(s.Metric) == kind })
}
