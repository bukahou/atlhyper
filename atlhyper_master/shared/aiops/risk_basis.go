package aiops

// 事件的来源（Incident.Source）
const (
	IncidentSourceDetected  = "detected"  // 系统自己发现（风险状态机）
	IncidentSourceCondition = "condition" // 用户定的告警条件过线
	IncidentSourceDetector  = "detector"  // 自带检测（从外面打不开、证书快到期）过线
)

// 事件风险的来历（Incident.RiskBasis）
const (
	// RiskBasisEngine 引擎对实体的打分（系统自己发现的事件）
	RiskBasisEngine = "engine"
	// RiskBasisSeverity 按条件 / 自带检测的严重度换算的常数（条件与自带检测开的事件）：不是测出来的
	RiskBasisSeverity = "severity"
)

// RiskBasisOf 事件来源 → 风险的来历：告警条件与自带检测开的事件，峰值风险取严重度那一档的下沿，成员风险是引擎另打的分，
// 两个数都不是这起事件的「风险」，页面、通知、AI 的上下文都改写严重度
func RiskBasisOf(source string) string {
	if source == IncidentSourceCondition || source == IncidentSourceDetector {
		return RiskBasisSeverity
	}
	return RiskBasisEngine
}
