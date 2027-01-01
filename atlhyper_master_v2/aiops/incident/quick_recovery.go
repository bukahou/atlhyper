// atlhyper_master_v2/aiops/incident/quick_recovery.go
// 「很快自己恢复」的口径：复盘标不需要（进入恢复观察时）与自动深度分析先等一小段（等到时）共用这一个判断
package incident

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// QuickSelfRecovered 很快自己恢复的：累计异常不到 model.PostmortemQuickRecoverySeconds（时长不知道或为 0 的不算）、
// 时间线里没有人认领或转交过、没有批准或执行过方案、不是因为对象被删而恢复（subjectGone）。
// 累计异常按事件页同一个数（d.ActiveSeconds：进行中、风险已回落在确认的，只算到回落那一刻）
func QuickSelfRecovered(d *aiops.IncidentDetail, subjectGone bool) bool {
	if d == nil || subjectGone || d.EndUnknown || d.ActiveSeconds <= 0 || d.ActiveSeconds >= model.PostmortemQuickRecoverySeconds {
		return false
	}
	for _, row := range d.Timeline {
		switch row.EventType {
		case aiops.TimelineClaimed, aiops.TimelineHandedOff, aiops.TimelinePlanApproved, aiops.TimelinePlanExecuted:
			return false
		}
	}
	return true
}
