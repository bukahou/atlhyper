package source

import (
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// tellsAtOnce 「高」以上的不等升级（再坏满五分钟）：开立、或升到「高」的那一刻就告诉人。没升级就好了、又坏的照旧等升级：
// 一阵一阵的，每次开头都说一遍只是刷屏。
// 条件与自带检测开的不在此列：开立与升级是同一刻，由升级那条说
func tellsAtOnce(t aiops.IncidentTransition) bool {
	return !severityBased(t) && incidentSeverity(t.Severity).Rank() >= alert.SeverityHigh.Rank()
}

// raisedAlert 严重度升高了：还没升级的，升到「高」才说 —— 还没说过的照开立的说；早就说过（高 → 严重）、或升级过的是升级
func raisedAlert(transition aiops.IncidentTransition, policy *database.NotifyPolicy) (alert.Alert, bool) {
	if transition.ToState != aiops.StateIncident {
		if !tellsAtOnce(transition) {
			return alert.Alert{}, false
		}
		if incidentSeverity(transition.PreviousSeverity).Rank() < alert.SeverityHigh.Rank() {
			return openingAlert(transition, policy, alert.KindFiring, happened(alert.SummaryEscalated, transition))
		}
	}
	raised := happened(alert.SummarySeverityRaised, transition)
	raised.Severity = incidentSeverity(transition.Severity)
	if from, known := alert.ParseSeverity(transition.PreviousSeverity); known {
		raised.From = from
	}
	return openingAlert(transition, policy, alert.KindEscalated, raised)
}
