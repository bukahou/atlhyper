package source

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

// memoryKilledFirst 容器内存撑满被终止、还没升级、24 小时里的第一次
func memoryKilledFirst(t aiops.IncidentTransition) bool {
	return t.MemoryKill != nil && t.MemoryKill.First && t.Expected == nil
}

// memoryKillAlert 内存撑满被终止的几种特别的处理：第一次就触发；这一起已经告诉过、之后只是别的副本也被终止了一次又都起来的，
// 不再发，恢复时结束、不另发。decided = 按这里的来
func memoryKillAlert(t aiops.IncidentTransition, policy *database.NotifyPolicy) (a alert.Alert, produced, decided bool) {
	switch {
	case memoryKilledFirst(t):
		a, produced = openingAlert(t, policy, alert.KindFiring, alert.SummaryFacts{Code: alert.SummaryMemoryKill, MemoryKill: t.MemoryKill})
		return a, produced, true
	case t.MemoryKill == nil || !t.MemoryKill.Told:
		return alert.Alert{}, false, false
	case t.Kind == aiops.TransitionRecoveryStarted:
		return closingAlert(t, alert.SummaryFacts{Code: alert.SummaryMemoryQuiet}, true), true, true
	}
	return alert.Alert{}, false, true
}
