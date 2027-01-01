package chain

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// CurrentRound 复发过的事件只看这一轮（最后一段与之前挨得近的几段，见 incident.RoundStart）：时间轴、各环的起点、变更与作业都按这一轮的起点算。
// 返回的详情是副本：开始换成这一轮的起点，已不在异常中的异常时长换成从这一轮起点到风险回落（DurationS 的终点）；
// 只在这一轮之前出现过的信号去掉，跨进这一轮的起点不早于这一轮的起点（库里的信号只记第一次出现，分不出这一轮里谁先）。
// 没复发过、或这一轮就从事件开始起的原样返回
func CurrentRound(detail *aiops.IncidentDetail, signals []aiops.MemberSignal) (*aiops.IncidentDetail, []aiops.MemberSignal) {
	start := detail.RoundStartedAt
	if detail.Episodes <= 1 || !start.After(detail.StartedAt) {
		return detail, signals
	}
	cp := *detail
	if cp.State != aiops.StateWarning && cp.State != aiops.StateIncident {
		end := detail.StartedAt.Add(time.Duration(detail.DurationS) * time.Second)
		cp.DurationS = max(0, int64(end.Sub(start)/time.Second))
	}
	cp.StartedAt = start
	out := make([]aiops.MemberSignal, 0, len(signals))
	for _, s := range signals {
		if s.LastSeen.Before(start) {
			continue
		}
		if s.FirstSeen.Before(start) {
			s.FirstSeen = start
		}
		out = append(out, s)
	}
	return &cp, out
}

// roundOf 时间轴覆盖的这一轮的各段（第 RoundFirstEpisode 段到最后一段）；没复发过、或没有各段的起止时为 nil
func roundOf(detail *aiops.IncidentDetail) *model.ChainRound {
	first := max(detail.RoundFirstEpisode, 1)
	if detail.Episodes <= 1 || len(detail.Segments) < first {
		return nil
	}
	out := &model.ChainRound{FirstEpisode: first, LastEpisode: len(detail.Segments), Segments: []model.ChainRoundSegment{}}
	for i, seg := range detail.Segments[first-1:] {
		s := model.ChainRoundSegment{Episode: first + i, StartedAt: utc(seg.StartedAt)}
		if seg.EndedAt != nil {
			end := utc(*seg.EndedAt)
			s.EndedAt = &end
		}
		out.Segments = append(out.Segments, s)
	}
	return out
}
