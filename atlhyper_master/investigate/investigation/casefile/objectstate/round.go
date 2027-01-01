// 这一轮从什么时候起、上一次退出是不是这一轮的：Pod 状态、资源看哪一段、同类 Pod 都按它判
package objectstate

import (
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// SegmentsOf 事件出问题的各段（与事件页同一个算法：incident.SegmentsOf）
func SegmentsOf(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) []incident.Segment {
	return incident.SegmentsOf(aiops.Incident{State: aiops.EntityState(inc.State), Recurrence: inc.Recurrence, StartedAt: inc.StartedAt,
		DurationS: inc.DurationS, ResolvedAt: inc.ResolvedAt}, timeline)
}

// incidentRound 这一轮：起点，与是不是复发后另起的一轮（不是从事件开始算的）。零值 = 起点未知
type incidentRound struct {
	Start    time.Time
	recurred bool
}

// RoundOf 这一轮（按完整时间线分轮，与事件页同一个算法：incident.RoundStart）
func RoundOf(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) incidentRound {
	segments := SegmentsOf(inc, timeline)
	i := incident.RoundStart(segments)
	return incidentRound{Start: segments[i].StartedAt, recurred: i > 0}
}

// startLabel 起点在上下文里的说法：复发后另起的一轮说「这一轮起点」，否则说「这次事件开始」
func (r incidentRound) startLabel() string {
	if r.recurred {
		return "这一轮起点"
	}
	return "这次事件开始"
}

// terminationNote 上一次结束与这一轮的关系（接在「上次退出」后面）：早于起点再往前 baseline.RecentCrashWindow 的是之前留下的、
// 不是这一轮的原因；有原因而时刻没有或认不出时写明核对不了。起点未知时不判
func (r incidentRound) terminationNote(c cluster.PodContainerDetail) string {
	if c.LastTerminationReason == "" || r.Start.IsZero() {
		return ""
	}
	this := "这次"
	if r.recurred {
		this = "这一轮"
	}
	at, ok := c.LastTerminatedAt()
	switch {
	case !ok:
		return "（结束时刻未知，核对不了是不是" + this + "的）"
	case !at.Before(r.Start.Add(-baseline.RecentCrashWindow)):
		return ""
	case r.recurred:
		return "（早于这一轮起点，是之前几轮留下的，不是这一轮的原因）"
	}
	return "（早于这次事件开始，不是这次的原因）"
}
