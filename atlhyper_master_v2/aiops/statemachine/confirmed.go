// atlhyper_master_v2/aiops/statemachine/confirmed.go
// 送来之前就已经连续确认过的风险（aiops.SubjectRisk.Confirmed）：不再等保持期
package statemachine

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// confirmedFor 正在满足的出口是不是抬升类（通往警告、事件中），而且单凭已经确认过的那一份就满足。
// 别的信号把风险抬过线、确认过的那一份自己不到线时照常等。确定全断的（AllDown）升级不用再等着看；开立照常等
func confirmedFor(entry *aiops.StateMachineEntry, cond *exitCondition, risk *aiops.SubjectRisk, now time.Time) bool {
	if risk.AllDown && cond.to == aiops.StateIncident {
		return true
	}
	if risk.Confirmed == nil || cond.to == aiops.StateRecovery {
		return false
	}
	own := matchExitCondition(entry, risk.Confirmed.RFinal, now)
	return own != nil && own.to == cond.to
}

// newEntry 一个主体刚见到时的条目
func newEntry(clusterID, subjectKey string) *aiops.StateMachineEntry {
	return &aiops.StateMachineEntry{ClusterID: clusterID, SubjectKey: subjectKey, CurrentState: aiops.StateHealthy}
}
