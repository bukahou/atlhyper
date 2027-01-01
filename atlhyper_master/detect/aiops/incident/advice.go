package incident

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// AdviceStatusOf 一份调查结论（writtenAt 写的）里的建议现在还适不适用，与从什么时候起不适用：
//   - 事件还在异常中：结论写在这一轮开始之前（复发后还没重查）→ earlier_round（since = 这一轮开始）；否则 current
//   - 已进入恢复观察 / 已关闭：结论写在最后一段异常进入恢复观察之前 → recovered / closed（since = 进入恢复观察的时刻；
//     没记恢复就关闭的（失联）取关闭时刻）；写在那之后的（恢复后才查的）→ current
//
// timeline 是事件的全部时间线（复发、进入恢复观察按它认，与 ActiveWindow 同一个口径）
func AdviceStatusOf(inc aiops.Incident, timeline []*aiops.IncidentTimeline, writtenAt time.Time) (status string, since time.Time) {
	switch inc.State {
	case aiops.StateRecovery, aiops.StateStable:
	default:
		if inc.BeforeRound(writtenAt) {
			return model.AdviceEarlierRound, inc.RoundStartedAt
		}
		return model.AdviceCurrent, time.Time{}
	}
	rows := make([]*database.AIOpsIncidentTimeline, len(timeline))
	for i, t := range timeline {
		rows[i] = &database.AIOpsIncidentTimeline{Timestamp: t.Timestamp, EventType: t.EventType, Detail: t.Detail}
	}
	ended, recovered := ActiveWindow(rows)
	if !recovered {
		if inc.ResolvedAt == nil {
			return model.AdviceCurrent, time.Time{} // 读不到进入恢复观察的时刻：不说不适用
		}
		ended = *inc.ResolvedAt
	}
	if !writtenAt.Before(ended) {
		return model.AdviceCurrent, time.Time{}
	}
	if inc.State == aiops.StateStable {
		return model.AdviceClosed, ended
	}
	return model.AdviceRecovered, ended
}
