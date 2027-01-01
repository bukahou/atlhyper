// 复发过的事件在调查上下文里怎么写开始：最早那次、这一轮（挨得近的几段）、最后一段、各段的起止
package investigation

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// describeStart 「开始时间」一行；复发过的写这一轮与各段
func describeStart(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) string {
	segments := segmentsOf(inc, timeline)
	if len(segments) <= 1 {
		return "开始时间: " + stamp(inc.StartedAt)
	}
	loc := inc.StartedAt.Location()
	first := incident.RoundStart(segments)
	last := len(segments) - 1
	clock := func(t time.Time) string { return modeltime.Stamp(t, loc) }
	within := formatDuration(model.IncidentRecurWithinSeconds)
	var b strings.Builder
	fmt.Fprintf(&b, "最早开始: %s（这起事件第一次出问题）\n", stamp(inc.StartedAt))
	fmt.Fprintf(&b, "  共 %d 段（恢复观察中又出问题算同一起事件的下一段）\n", len(segments))
	roundStart := clock(segments[first].StartedAt)
	if first == last {
		fmt.Fprintf(&b, "  这一轮开始: %s（第 %d 段：与上一段的恢复相隔 %s以上，这一轮只有这一段；判断什么时候开始、哪些变更与作业在它之前，以这一轮的开始为准）\n",
			roundStart, first+1, within)
	} else {
		fmt.Fprintf(&b, "  这一轮开始: %s（第 %d–%d 段：各段与上一段的恢复相隔不到 %s，是同一个毛病反复；判断什么时候开始、哪些变更与作业在它之前，以这一轮的开始为准）\n",
			roundStart, first+1, last+1, within)
		fmt.Fprintf(&b, "  最后一段开始: %s（第 %d 段）\n", clock(segments[last].StartedAt), last+1)
	}
	b.WriteString("  各段:")
	for i, seg := range segments {
		if i == last && lostWhileOngoing(inc, seg) {
			fmt.Fprintf(&b, "\n    第 %d 段: %s → 不知道何时结束（%s 因失联关闭）", i+1, clock(seg.StartedAt), clock(*seg.EndedAt))
			continue
		}
		if seg.EndedAt == nil {
			ending := "没记下恢复"
			if i == last {
				ending = "还在异常中"
			}
			fmt.Fprintf(&b, "\n    第 %d 段: %s → %s", i+1, clock(seg.StartedAt), ending)
			continue
		}
		fmt.Fprintf(&b, "\n    第 %d 段: %s → %s（%s）", i+1, clock(seg.StartedAt), clock(*seg.EndedAt), formatDuration(int64(seg.EndedAt.Sub(seg.StartedAt)/time.Second)))
	}
	return b.String()
}

// describeRecurredDurations 复发过的事件：全程与这一轮的跨度、累计异常、段数（与事件页同一份段、同一个累计算法），
// 写明哪个是跨度、哪个是累计，模型写时长与段数时引用这里的数，不从时间线自己推；后面接当前阶段
func describeRecurredDurations(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline, now time.Time) string {
	segments := segmentsOf(inc, timeline)
	first, last := incident.RoundStart(segments), len(segments)-1
	round := segments[first:]
	var b strings.Builder
	b.WriteString("时长（按各段算好；写时长与段数时引用这里的数，不要从时间线自己推，跨度不等于累计）:\n")
	fmt.Fprintf(&b, "    全程: 共 %d 段；跨度 %s（最早开始 → %s，含各段之间已恢复的时间）；累计异常 %s（各段相加，不含已恢复的时间）\n",
		len(segments), formatDuration(incident.SpanSecondsOf(segments, now)), spanEndText(segments, inc.StartedAt.Location()), formatDuration(incident.ActiveSecondsOf(segments, now)))
	if first == last {
		fmt.Fprintf(&b, "    这一轮: 只有第 %d 段，异常 %s", last+1, formatDuration(incident.ActiveSecondsOf(round, now)))
	} else {
		fmt.Fprintf(&b, "    这一轮: 第 %d–%d 段（%d 段）；跨度 %s；累计异常 %s", first+1, last+1, len(round),
			formatDuration(incident.SpanSecondsOf(round, now)), formatDuration(incident.ActiveSecondsOf(round, now)))
	}
	switch {
	case segments[last].EndedAt == nil:
		fmt.Fprintf(&b, "\n  当前: 还在异常中（第 %d 段从 %s 起）", last+1, modeltime.Stamp(segments[last].StartedAt, inc.StartedAt.Location()))
	case inc.ResolvedAt != nil:
		fmt.Fprintf(&b, "\n  当前: 已关闭（%s）", stamp(*inc.ResolvedAt))
	default:
		fmt.Fprintf(&b, "\n  当前: 恢复观察期（距开始 %s；%s 内无复发才关闭）", formatDuration(inc.DurationS), observationPeriodText(inc))
	}
	return b.String()
}

// lostWhileOngoing 因失联关闭时这一段还没记下回落：段的结束填的是关闭时刻，不是恢复时刻
func lostWhileOngoing(inc *database.AIOpsIncident, seg incident.Segment) bool {
	return aiops.ClosedLost(inc.CloseReason) && inc.ResolvedAt != nil && seg.EndedAt != nil && seg.EndedAt.Equal(*inc.ResolvedAt)
}

// spanEndText 跨度的终点怎么写：最后一段回落的时刻，还在异常中为「现在」
func spanEndText(segments []incident.Segment, loc *time.Location) string {
	last := segments[len(segments)-1]
	if last.EndedAt == nil {
		return "现在（还在异常中）"
	}
	return "最后一段回落 " + modeltime.Stamp(*last.EndedAt, loc)
}

// segmentsOf 事件出问题的各段（与事件页同一个算法：incident.SegmentsOf）
func segmentsOf(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) []incident.Segment {
	return incident.SegmentsOf(aiops.Incident{State: aiops.EntityState(inc.State), Recurrence: inc.Recurrence, StartedAt: inc.StartedAt,
		DurationS: inc.DurationS, ResolvedAt: inc.ResolvedAt}, timeline)
}

// roundStart 这一轮的起点（incident.RoundStart）；没复发过就是事件的开始。按时间关联的证据窗口从它算
func roundStart(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) time.Time {
	return roundOf(inc, timeline).start
}

// fromEarlierRound 按 asOf 的情况查的结论是不是上一轮的：早于这一轮的起点（起点不知道时不说是）
func fromEarlierRound(asOf, roundStart time.Time) bool {
	return aiops.IncidentEpisodes{RoundStartedAt: roundStart}.BeforeRound(asOf)
}

// recovered 事件已进入恢复观察或已关闭
func recovered(inc *database.AIOpsIncident) bool {
	return inc.State == string(aiops.StateRecovery) || inc.State == string(aiops.StateStable)
}

// incidentRound 这一轮：起点，与是不是复发后另起的一轮（不是从事件开始算的）。零值 = 起点未知
type incidentRound struct {
	start    time.Time
	recurred bool
}

// roundOf 这一轮（按完整时间线分轮，与事件页同一个算法：incident.RoundStart）
func roundOf(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) incidentRound {
	segments := segmentsOf(inc, timeline)
	i := incident.RoundStart(segments)
	return incidentRound{start: segments[i].StartedAt, recurred: i > 0}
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
	if c.LastTerminationReason == "" || r.start.IsZero() {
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
	case !at.Before(r.start.Add(-baseline.RecentCrashWindow)):
		return ""
	case r.recurred:
		return "（早于这一轮起点，是之前几轮留下的，不是这一轮的原因）"
	}
	return "（早于这次事件开始，不是这次的原因）"
}

// observationPeriodText 这起事件的恢复观察期（与推进事件时同一条规则：aiops.ObservationPeriodOf）
func observationPeriodText(inc *database.AIOpsIncident) string {
	return fmt.Sprintf("%dh", int(aiops.ObservationPeriodOf(inc.Source, inc.EscalatedAt != nil, inc.IsExpected())/time.Hour))
}
