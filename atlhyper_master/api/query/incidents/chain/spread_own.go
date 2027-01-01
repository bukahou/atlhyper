package chain

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// isOwn 这一行就是事件自己，而且事件记的是真的坏着的那一段（以前的事件照旧从曲线上找）
func isOwn(l *model.ChainLane, detail *aiops.IncidentDetail) bool {
	return detail.TimesReal && l.Linked == nil && spreadRole(l) == model.SpreadSource
}

// ownParts 事件自己坏着的各段：起止就是事件记下的那几段（列表、标题、通知说的是同一份），end 是最后一段到哪为止；
// 曲线上看到的（onCurve）只用来分出一段中间好没好过，不改起止
func ownParts(detail *aiops.IncidentDetail, onCurve []timeSpan, end time.Time) []timeSpan {
	segments := []timeSpan{{detail.StartedAt, end}}
	if first := max(detail.RoundFirstEpisode, 1); detail.Episodes > 1 && len(detail.Segments) >= first {
		segments = spansOf(detail.Segments[first-1:], end)
	}
	return splitByCurve(segments, onCurve)
}

// linkedParts 牵连进来的那一起坏着的各段：坏过几次的照它自己记下的，时间轴之前就好了的不画；只坏过一次、读不到各段的是一整段
func linkedParts(ref aiops.IncidentLinkRef, times []time.Time, end time.Time, live bool) ([]timeSpan, bool) {
	if n := len(ref.Segments); n > 1 {
		parts := slices.DeleteFunc(spansOf(ref.Segments, end), func(p timeSpan) bool {
			return !p.to.After(p.from) || len(times) > 0 && !p.to.After(times[0])
		})
		if len(parts) > 0 {
			return parts, live && ref.Segments[n-1].EndedAt == nil
		}
	}
	if ref.EndedAt != nil {
		return []timeSpan{{ref.StartedAt, *ref.EndedAt}}, false
	}
	return []timeSpan{{ref.StartedAt, end}}, live
}

// spansOf 记下的各段；还没好的那一段到 end 为止
func spansOf(segments []aiops.IncidentSegment, end time.Time) []timeSpan {
	out := make([]timeSpan, len(segments))
	for i, seg := range segments {
		out[i] = timeSpan{seg.StartedAt, end}
		if seg.EndedAt != nil {
			out[i].to = *seg.EndedAt
		}
	}
	return out
}

// splitByCurve 记下的每一段里，曲线上中间好过的再分开；每一段的起止仍是记下的
func splitByCurve(segments, onCurve []timeSpan) []timeSpan {
	var out []timeSpan
	for _, seg := range segments {
		inside := len(out)
		for _, p := range onCurve {
			if p.to.After(seg.from) && p.from.Before(seg.to) {
				out = append(out, p)
			}
		}
		if len(out) == inside {
			out = append(out, seg)
		}
		out[inside].from, out[len(out)-1].to = seg.from, seg.to
	}
	return out
}
