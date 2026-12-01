package chain

import (
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
)

// whyOf 规则：源头被终止过几次 / 是最早出问题的；其余说比源头晚多久；节点没有压力且其它 Pod 都正常就排除它；
// 什么信号都没有的说明只是事件成员
func whyOf(lane *model.ChainLane, node *nodeHealth) *model.EvidenceWhy {
	why := func(tone model.Tone, code string, params map[string]any) *model.EvidenceWhy {
		return &model.EvidenceWhy{Tone: tone, Phrase: model.NewPhrase(code, params), Source: "rules"}
	}
	switch {
	case lane.Role == model.ChainRoleRoot:
		killed := 0
		for _, m := range lane.Marks {
			if m.Kind == "oom_killed" || m.Kind == "killed" || m.Kind == "backoff" {
				killed++
			}
		}
		if killed > 0 {
			return why(model.ToneCrit, insight.CodeWhyRootKilled, map[string]any{"count": killed})
		}
		return why(model.ToneCrit, insight.CodeWhyRootFirst, nil)
	case lane.Role == model.ChainRolePropagated && lane.DelayFromRootSeconds != nil:
		return why(model.ToneWarn, insight.CodeWhyPropagated, map[string]any{"delaySeconds": *lane.DelayFromRootSeconds})
	case node != nil && !node.pressured && node.podsOK == node.podsTotal:
		return why(model.ToneOK, insight.CodeWhyNodeRuledOut, map[string]any{"ok": node.podsOK})
	case lane.OnsetIndex == nil:
		return why(model.ToneOK, insight.CodeWhyNoSignal, nil)
	}
	return nil
}
