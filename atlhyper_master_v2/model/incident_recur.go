// atlhyper_master_v2/model/incident_recur.go
// 事件恢复后再出问题：算同一起（复发、按段记开始）还是另开一起
package model

import "time"

// IncidentRecurWithinSeconds 事件进入恢复观察后，多久之内再出问题仍算同一起（记复发）；稳定满这么久再出问题另开一起。
// 恢复观察期（48 小时）只表示事件是否彻底结束，不决定并不并
const IncidentRecurWithinSeconds = 3600

// SameIncidentAfterRecovery 恢复（recoveredAt）后，新的一段从 segmentStart 开始出问题：稳定不到 IncidentRecurWithinSeconds 算同一起。
// 恢复时刻不知道时算同一起（不另开）
func SameIncidentAfterRecovery(recoveredAt, segmentStart time.Time) bool {
	if recoveredAt.IsZero() {
		return true
	}
	return segmentStart.Sub(recoveredAt) < time.Duration(IncidentRecurWithinSeconds)*time.Second
}
