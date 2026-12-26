package chain

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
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
		segments = segments[:0]
		for _, seg := range detail.Segments[first-1:] {
			one := timeSpan{seg.StartedAt, end}
			if seg.EndedAt != nil {
				one.to = *seg.EndedAt
			}
			segments = append(segments, one)
		}
	}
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
