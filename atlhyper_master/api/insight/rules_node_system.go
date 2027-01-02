package insight

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// systemPhrases 一个节点现在不对的（连接跟踪表快满、没在对时），与里面最重的颜色；都正常、没读到时为空
func systemPhrases(node *model.NodeMetricsView) ([]model.Phrase, model.Tone) {
	return phrases.NodeSystemNow(node), worstSystemTone(node)
}

func worstSystemTone(node *model.NodeMetricsView) model.Tone {
	tone := model.ToneOK
	for _, s := range node.SystemTroubles() {
		if tone != model.ToneCrit {
			tone = s.Tone
		}
	}
	return tone
}

// systemAttention 各节点里连接跟踪表快满的、没在对时的各说一句：有几个，最满的（第一个）是哪个；都没有时为空
func systemAttention(views []model.NodeMetricsView) ([]model.Phrase, model.Tone) {
	var full, unsynced *model.NodeMetricsView
	fulls, unsynceds, tone := 0, 0, model.ToneOK
	for i := range views {
		v := &views[i]
		for _, s := range v.SystemTroubles() {
			if s.Code == model.NodeStatusClock {
				if unsynceds++; unsynced == nil {
					unsynced = v
				}
				continue
			}
			if fulls++; full == nil || *v.ConntrackUsagePct > *full.ConntrackUsagePct {
				full = v
			}
		}
		if t := worstSystemTone(v); t != model.ToneOK && tone != model.ToneCrit {
			tone = t
		}
	}
	var out []model.Phrase
	if full != nil {
		out = append(out, model.NewPhrase(phrases.CodeInfraConntrack, map[string]any{"count": fulls, "node": full.NodeName, "pct": round1(*full.ConntrackUsagePct)}))
	}
	if unsynced != nil {
		out = append(out, model.NewPhrase(phrases.CodeInfraClock, map[string]any{"count": unsynceds, "node": unsynced.NodeName}))
	}
	return out, tone
}
