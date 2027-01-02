package phrases

import (
	"math"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// NodeSystemNow 一台机器现在不对的：连接跟踪表快满、没在对时，各一句；都正常、没读到时为空
func NodeSystemNow(v *model.NodeMetricsView) []model.Phrase {
	var out []model.Phrase
	for _, s := range v.SystemTroubles() {
		switch s.Code {
		case model.NodeStatusConntrack:
			out = append(out, model.NewPhrase(CodeNodeConntrack, map[string]any{"pct": math.Round(*v.ConntrackUsagePct*10) / 10}))
		case model.NodeStatusClock:
			out = append(out, model.NewPhrase(CodeNodeClockUnsynced, nil))
		}
	}
	return out
}

// NodeOOMKilled 最近 24 小时里有进程因为内存不够被终止；没有新增、不知道时为 nil。不够 24 小时的照实写有几小时
func NodeOOMKilled(v *model.NodeMetricsView, now time.Time) *model.Phrase {
	k := v.Memory.OOMKillsRecent
	if k == nil || k.Count <= 0 {
		return nil
	}
	hours := int(min(24, max(1, math.Round(now.Sub(k.From).Hours()))))
	p := model.NewPhrase(CodeNodeOOMKilled, map[string]any{"count": k.Count, "hours": hours})
	return &p
}
