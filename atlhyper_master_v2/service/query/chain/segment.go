package chain

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// CurrentSegment 复发过的事件只看这一段（最后一段）：时间轴、各环的起点、变更与作业都按这一段的开始算。
// 返回的详情是副本：开始换成这一段的开始，已不在异常中的异常时长换成这一段的（到最后一次进入恢复观察）；
// 只在前几段出现过的信号去掉，跨进这一段的起点不早于这一段的开始（库里的信号只记第一次出现，分不出这一段里谁先）。
// 没复发过的原样返回
func CurrentSegment(detail *aiops.IncidentDetail, signals []aiops.MemberSignal) (*aiops.IncidentDetail, []aiops.MemberSignal) {
	seg := detail.LastActiveAt
	if detail.Episodes <= 1 || !seg.After(detail.StartedAt) {
		return detail, signals
	}
	cp := *detail
	if cp.State != aiops.StateWarning && cp.State != aiops.StateIncident {
		end := detail.StartedAt.Add(time.Duration(detail.DurationS) * time.Second)
		cp.DurationS = max(0, int64(end.Sub(seg)/time.Second))
	}
	cp.StartedAt = seg
	out := make([]aiops.MemberSignal, 0, len(signals))
	for _, s := range signals {
		if s.LastSeen.Before(seg) {
			continue
		}
		if s.FirstSeen.Before(seg) {
			s.FirstSeen = seg
		}
		out = append(out, s)
	}
	return &cp, out
}
