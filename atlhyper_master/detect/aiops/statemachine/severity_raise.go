package statemachine

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/severity"
)

// raiseSeverity 本轮风险（只按新证据算的那一份）对应的严重度高于已记录的峰值时升档，返回是否升了。
// 对应的严重度经 SubjectRisk.Severity 封顶（工作负载的可用副本够数时最高到「高」）；已记下的峰值不回头降
func raiseSeverity(entry *aiops.StateMachineEntry, risk *aiops.SubjectRisk) bool {
	current, _ := risk.Severity()
	if severity.Rank(current) <= severity.Rank(entry.Severity) {
		return false
	}
	entry.Severity = current
	return true
}
