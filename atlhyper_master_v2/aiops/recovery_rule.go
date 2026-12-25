package aiops

import "time"

// ClosedLost 事件因失联关闭（主体长时间没有被评估：对象已删除或 Agent 断连）。
// 关闭时刻不是恢复时刻，实际何时恢复不知道：平均恢复时间、最后恢复、复盘与给模型的计时都不把它当恢复
func ClosedLost(closeReason string) bool { return closeReason == CloseReasonStale }

// ClosedAsNewUsual 事件是人认作新的平时关掉的：东西还是那个样子，不算恢复
func ClosedAsNewUsual(closeReason string) bool { return closeReason == CloseReasonNewUsual }

// IncidentRecovery 一起事件算不算已经恢复（事件页的汇总、简报、复盘、给模型的事件行同一个判断）
type IncidentRecovery struct {
	// Recovered 已经恢复：恢复观察中的、观察期满关闭的（关闭原因没记下的旧数据也按观察期满算）；失联关闭的、人认作新的平时的不算
	Recovered bool
	// Closed 事件已关闭（含失联关闭的）
	Closed bool
	// Lost 失联关闭：不算恢复，实际何时恢复不知道
	Lost bool
	// NewUsual 人认作了新的平时：没有恢复，也不再当问题
	NewUsual bool
	// End 异常结束的时刻（开始 + 持续时长）；只在 Recovered 时有值
	End time.Time
}

// RecoveryOf 按状态、是否已关闭、关闭原因、开始与持续时长判断。持续时长：恢复观察中的是进入观察期时记下的，观察期满关闭的沿用它
func RecoveryOf(state EntityState, closed bool, closeReason string, startedAt time.Time, durationS int64) IncidentRecovery {
	closed = closed || state == StateStable
	r := IncidentRecovery{Closed: closed}
	if closed && ClosedLost(closeReason) {
		r.Lost = true
		return r
	}
	if closed && ClosedAsNewUsual(closeReason) {
		r.NewUsual = true
		return r
	}
	r.Recovered = closed || state == StateRecovery
	if r.Recovered {
		r.End = startedAt.Add(time.Duration(durationS) * time.Second)
	}
	return r
}

// Recovery 这起事件算不算已经恢复（RecoveryOf）
func (inc *Incident) Recovery() IncidentRecovery {
	return RecoveryOf(inc.State, inc.ResolvedAt != nil, inc.CloseReason, inc.StartedAt, inc.DurationS)
}
