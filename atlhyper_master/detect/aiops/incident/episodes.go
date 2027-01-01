package incident

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// ActivityOf 事件实际出问题的几段：开始与每次复发各起一段，进入恢复观察止一段。
// 还在异常中的最后一段算到 now，失联关闭的算到关闭时刻。
// 没复发过的只有一段，时长沿用 durationS（同一个口径：开始 → 进入恢复观察 / 现在），不读时间线
func ActivityOf(inc aiops.Incident, timeline []*database.AIOpsIncidentTimeline, now time.Time) aiops.IncidentEpisodes {
	if inc.Recurrence == 0 {
		return endUnknown(inc, aiops.IncidentEpisodes{LastActiveAt: inc.StartedAt, EndedAt: SegmentsOf(inc, nil)[0].EndedAt, ActiveSeconds: max(inc.DurationS, 0), Episodes: 1, RoundStartedAt: inc.StartedAt, RoundFirstEpisode: 1})
	}
	segments := SegmentsOf(inc, timeline)
	round := RoundStart(segments)
	out := aiops.IncidentEpisodes{LastActiveAt: segments[len(segments)-1].StartedAt, EndedAt: segments[len(segments)-1].EndedAt, Episodes: len(segments),
		RoundStartedAt: segments[round].StartedAt, RoundFirstEpisode: round + 1}
	out.ActiveSeconds = ActiveSecondsOf(segments, now)
	return endUnknown(inc, out)
}

// endUnknown 失联关闭的事件不知道何时结束：出问题的时长不给数（列表、详情与给模型的同一个判断）
func endUnknown(inc aiops.Incident, ep aiops.IncidentEpisodes) aiops.IncidentEpisodes {
	if inc.Recovery().Lost {
		ep.ActiveSeconds, ep.EndedAt, ep.EndUnknown = 0, nil, true
	}
	return ep
}

// ActiveSecondsOf 几段出问题的时长相加（不含两段之间已恢复的时间）；没记下结束的那段算到 now。
// 事件页的累计（ActivityOf）与调查上下文的累计都用它
func ActiveSecondsOf(segments []Segment, now time.Time) int64 {
	var total time.Duration
	for _, seg := range segments {
		end := now
		if seg.EndedAt != nil {
			end = *seg.EndedAt
		}
		if end.After(seg.StartedAt) {
			total += end.Sub(seg.StartedAt)
		}
	}
	return int64(total / time.Second)
}

// SpanSecondsOf 从第一段开始到最后一段回落（还在异常中为 now）的跨度，含各段之间已恢复的时间；没有段为 0
func SpanSecondsOf(segments []Segment, now time.Time) int64 {
	if len(segments) == 0 {
		return 0
	}
	end := now
	if last := segments[len(segments)-1]; last.EndedAt != nil {
		end = *last.EndedAt
	}
	return max(int64(end.Sub(segments[0].StartedAt)/time.Second), 0)
}

// Segment 事件出问题的一段：从什么时候开始、什么时候结束（还在异常中为 nil）
type Segment = aiops.IncidentSegment

// RoundStart 这一轮从第几段起（下标，从 0 算）：从最后一段往前，这一段的开始与上一段的恢复相隔不到 model.IncidentRecurWithinSeconds
// 就继续往前（与推进事件时判「同一起」同一条规则 model.SameIncidentAfterRecovery，恢复也取同一个时刻：进入恢复观察的那一刻；
// 没记下时退回异常结束的时刻；都没记下算挨着），停下的那一段是这一轮的起点。
// 只有一段时是它自己；各段都挨得近时是第一段；空时为 0
func RoundStart(segments []Segment) int {
	i := len(segments) - 1
	for ; i > 0; i-- {
		var recovered time.Time
		if at := segments[i-1].RecoveredAt; at != nil {
			recovered = *at
		} else if end := segments[i-1].EndedAt; end != nil {
			recovered = *end
		}
		if !model.SameIncidentAfterRecovery(recovered, segments[i].StartedAt) {
			break
		}
	}
	return max(i, 0)
}

// SegmentsOf 事件出问题的各段（从早到晚，至少一段）：事件的开始与每次复发（时间线里「复发」记在那一段开始出问题的时刻）各起一段，
// 风险回落止一段（「风险回落」记在风险降下去的那一刻；之前的版本没有这一条，止于进入恢复观察）；漏记了恢复的，上一段算到下一次复发为止；失联关闭时还在异常中的那段止于关闭时刻。
// 没复发过的不读时间线：进入恢复观察的时刻 = 开始 + durationS
func SegmentsOf(inc aiops.Incident, timeline []*database.AIOpsIncidentTimeline) []Segment {
	ongoing := inc.State == aiops.StateWarning || inc.State == aiops.StateIncident
	if inc.Recurrence == 0 {
		seg := Segment{StartedAt: inc.StartedAt}
		if !ongoing && inc.DurationS > 0 {
			end := inc.StartedAt.Add(time.Duration(inc.DurationS) * time.Second)
			seg.EndedAt = &end
		}
		return []Segment{seg}
	}
	sorted := make([]*database.AIOpsIncidentTimeline, len(timeline))
	copy(sorted, timeline)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Timestamp.Before(sorted[j].Timestamp) })

	out := []Segment{{StartedAt: inc.StartedAt}}
	for _, t := range sorted {
		cur := &out[len(out)-1]
		switch {
		case t.EventType == aiops.TimelineRecurrence:
			if cur.EndedAt == nil { // 漏记了恢复：上一段算到复发为止
				end := t.Timestamp
				cur.EndedAt = &end
			}
			out = append(out, Segment{StartedAt: t.Timestamp})
		case cur.EndedAt == nil && endsSegment(t) && !t.Timestamp.Before(cur.StartedAt):
			end := t.Timestamp
			cur.EndedAt = &end
		}
		if last := &out[len(out)-1]; last.RecoveredAt == nil && isRecoveryEntry(t) && !t.Timestamp.Before(last.StartedAt) {
			at := t.Timestamp
			last.RecoveredAt = &at
		}
	}
	if last := &out[len(out)-1]; last.EndedAt == nil && inc.ResolvedAt != nil {
		end := *inc.ResolvedAt
		last.EndedAt = &end
	}
	return out
}

// IncidentSegments 一起事件真的坏着的各段（同详情的 Segments）；没有这起事件为空
func (s *Store) IncidentSegments(ctx context.Context, incidentID string) ([]Segment, error) {
	row, err := s.repo.GetByID(ctx, incidentID)
	if err != nil || row == nil {
		return nil, err
	}
	timeline, err := s.repo.GetTimeline(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	return SegmentsOf(toAIOpsIncident(row), timeline), nil
}

// withActivity 列表里的每起补上出问题的几段：复发过的读一次它的时间线（只读复发过的，一页里通常只有几起）
func (s *Store) withActivity(ctx context.Context, list []*aiops.Incident, now time.Time) {
	for _, inc := range list {
		if inc.Recurrence == 0 {
			inc.IncidentEpisodes = ActivityOf(*inc, nil, now)
			continue
		}
		timeline, err := s.repo.GetTimeline(ctx, inc.ID)
		if err != nil {
			// 读不到时间线：时长沿用 durationS（开始 → 最后一次进入恢复观察），段数按复发次数
			log.Warn("读取事件时间线失败，出问题的时长沿用 durationS", "id", inc.ID, "err", err)
			inc.IncidentEpisodes = endUnknown(*inc, aiops.IncidentEpisodes{LastActiveAt: inc.StartedAt, ActiveSeconds: inc.DurationS, Episodes: inc.Recurrence + 1,
				RoundStartedAt: inc.StartedAt, RoundFirstEpisode: 1})
			continue
		}
		inc.IncidentEpisodes = ActivityOf(*inc, timeline, now)
	}
}
