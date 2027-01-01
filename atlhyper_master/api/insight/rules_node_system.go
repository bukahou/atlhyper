package insight

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// systemPhrases 现在不对的：连接跟踪表快满、没在对时；都正常、没读到时为空
func systemPhrases(node *model.NodeMetricsView) ([]model.Phrase, model.Tone) {
	var out []model.Phrase
	tone := model.ToneOK
	if lv := node.Levels.Conntrack; tight(lv) && node.ConntrackUsagePct != nil {
		out = append(out, model.NewPhrase(phrases.CodeNodeConntrack, map[string]any{"pct": round1(*node.ConntrackUsagePct)}))
		tone = model.ToneOfLevel(lv)
	}
	if tight(node.Levels.TimeSync) { // 检测照常，只是写的时刻不准
		out = append(out, model.NewPhrase(phrases.CodeNodeClockUnsynced, nil))
		if tone == model.ToneOK {
			tone = model.ToneWarn
		}
	}
	return out, tone
}

// oomPhrase 开机以来有进程因为内存不够被终止过；没有过、没读到时为 nil。是累计数，到重启才清，⛔ 不当成现在的状态
func oomPhrase(node *model.NodeMetricsView) *model.Phrase {
	if !tight(node.Levels.OOMKill) {
		return nil
	}
	p := model.NewPhrase(phrases.CodeNodeOOMKilled, map[string]any{"count": node.Memory.OOMKillTotal})
	return &p
}
