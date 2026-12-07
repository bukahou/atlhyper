// atlhyper_master_v2/aiops/enricher/context_round.go
// 复发过的事件在调查上下文里怎么写开始：最早那次、这一轮（挨得近的几段）、最后一段、各段的起止
package enricher

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// describeStart 「开始时间」一行；复发过的写这一轮与各段
func describeStart(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) string {
	segments := segmentsOf(inc, timeline)
	if len(segments) <= 1 {
		return "开始时间: " + inc.StartedAt.Format(summaryTime)
	}
	loc := inc.StartedAt.Location()
	first := incident.RoundStart(segments)
	last := len(segments) - 1
	// 跨天的段带日期，否则同一个「13:45」分不清是哪天
	clock := func(t time.Time) string {
		t = t.In(loc)
		if y, m, d := t.Date(); y != inc.StartedAt.Year() || m != inc.StartedAt.Month() || d != inc.StartedAt.Day() {
			return t.Format("01-02 15:04:05")
		}
		return t.Format("15:04:05")
	}
	within := formatDuration(model.IncidentRecurWithinSeconds)
	var b strings.Builder
	fmt.Fprintf(&b, "最早开始: %s（这起事件第一次出问题）\n", inc.StartedAt.Format(summaryTime))
	fmt.Fprintf(&b, "  共 %d 段（恢复观察中又出问题算同一起事件的下一段）\n", len(segments))
	roundStart := segments[first].StartedAt.In(loc).Format(summaryTime)
	if first == last {
		fmt.Fprintf(&b, "  这一轮开始: %s（第 %d 段：与上一段的恢复相隔 %s以上，这一轮只有这一段；判断什么时候开始、哪些变更与作业在它之前，以这一轮的开始为准）\n",
			roundStart, first+1, within)
	} else {
		fmt.Fprintf(&b, "  这一轮开始: %s（第 %d–%d 段：各段与上一段的恢复相隔不到 %s，是同一个毛病反复；判断什么时候开始、哪些变更与作业在它之前，以这一轮的开始为准）\n",
			roundStart, first+1, last+1, within)
		fmt.Fprintf(&b, "  最后一段开始: %s（第 %d 段）\n", segments[last].StartedAt.In(loc).Format(summaryTime), last+1)
	}
	b.WriteString("  各段:")
	for i, seg := range segments {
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

// segmentsOf 事件出问题的各段（与事件页同一个算法：incident.SegmentsOf）
func segmentsOf(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) []incident.Segment {
	return incident.SegmentsOf(aiops.Incident{State: aiops.EntityState(inc.State), Recurrence: inc.Recurrence, StartedAt: inc.StartedAt,
		DurationS: inc.DurationS, ResolvedAt: inc.ResolvedAt}, timeline)
}

// roundStart 这一轮的起点（incident.RoundStart）；没复发过就是事件的开始。按时间关联的证据窗口从它算
func roundStart(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) time.Time {
	segments := segmentsOf(inc, timeline)
	return segments[incident.RoundStart(segments)].StartedAt
}
