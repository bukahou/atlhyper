package chain

import (
	"math"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// WhyFromInvestigation 调查结论里关于这个实体的那条（按实体键对）：原因 > 排除 > 证实 > 不确定；对不上返回 nil。
// 每条都带调查的把握（pct，百分数）：模型写的结论只是这次调查的判断，页面按把握写，不当成定论
func WhyFromInvestigation(entityKey string, f model.InvestigationFindings) *model.EvidenceWhy {
	why, _ := investigationWhy(entityKey, f)
	return why
}

// InvestigationWhy 证据栏顶上的「为什么」用不用调查的结论：对得上这一环且把握到 InvestigationWhyMinConfidence 时给调查的那句；
// 对得上但把握不够时不给，另交回被压下的把握与门槛（「为什么」退回规则，调查的话只在调查卡里看）；对不上都不给
func InvestigationWhy(entityKey string, f model.InvestigationFindings) (*model.EvidenceWhy, *model.EvidenceHeld) {
	why, pct := investigationWhy(entityKey, f)
	if why == nil {
		return nil, nil
	}
	minPct := int(math.Round(model.InvestigationWhyMinConfidence * 100))
	if pct < minPct {
		return nil, &model.EvidenceHeld{Pct: pct, MinPct: minPct}
	}
	return why, nil
}

// placedCause 说得出在哪个实体上的一样原因
type placedCause struct {
	code, statement, entityKey string
	confidence                 float64
}

// placedCauses 先对的（settled）、别的判断都对不上时才对的（guesses）、别的判断用的把握。
// 分两栏的：查清了的先对（先根本原因），没查清的那一样排在最后；别的判断按两样里高的那个把握算——根本原因还不确定不压下已经查清的一层。
// 以前只有一句的：就是那一句，把握只有一个
func placedCauses(f model.InvestigationFindings) (settled, guesses []placedCause, rest float64) {
	c := f.Causes
	if c == nil {
		return []placedCause{{phrases.CodeWhyInvestigationRoot, f.RootCause.Statement, f.RootCause.EntityKey, f.Confidence}}, nil, f.Confidence
	}
	for _, x := range []struct {
		code string
		model.InvestigationCause
	}{{phrases.CodeWhyInvestigationRoot, c.Root}, {phrases.CodeWhyInvestigationDirect, c.Direct}} {
		p := placedCause{x.code, x.Statement, x.EntityKey, x.Confidence}
		if x.Clear {
			settled = append(settled, p)
		} else {
			guesses = append(guesses, p)
		}
	}
	return settled, guesses, max(c.Direct.Confidence, c.Root.Confidence)
}

func investigationWhy(entityKey string, f model.InvestigationFindings) (*model.EvidenceWhy, int) {
	percent := func(v float64) int { return int(math.Round(v * 100)) }
	settled, guesses, confidence := placedCauses(f)
	pct := percent(confidence)
	why := func(tone model.Tone, code string, params map[string]any) *model.EvidenceWhy {
		return &model.EvidenceWhy{Tone: tone, Phrase: model.NewPhrase(code, params), Source: "investigation"}
	}
	if entityKey == "" {
		return nil, pct
	}
	causeAt := func(list []placedCause) (*model.EvidenceWhy, int) {
		for _, c := range list {
			if c.entityKey == entityKey && c.statement != "" {
				return why(model.ToneCrit, c.code, map[string]any{"statement": c.statement, "pct": percent(c.confidence)}), percent(c.confidence)
			}
		}
		return nil, pct
	}
	if w, p := causeAt(settled); w != nil {
		return w, p
	}
	for _, g := range []struct {
		points []model.InvestigationPoint
		tone   model.Tone
		code   string
	}{
		{f.RuledOut, model.ToneOK, phrases.CodeWhyInvestigationRuledOut},
		{f.Confirmed, model.ToneWarn, phrases.CodeWhyInvestigationConfirmed},
		{f.Open, model.ToneWarn, phrases.CodeWhyInvestigationOpen},
	} {
		for _, p := range g.points {
			if p.EntityKey == entityKey {
				return why(g.tone, g.code, map[string]any{"statement": p.Statement, "basis": p.Basis, "pct": pct}), pct
			}
		}
	}
	return causeAt(guesses)
}

// whyOf 规则：源头被终止过几次 / 是集群里最早出问题的；外部探测比源头早时说外部先发现；其余说比源头晚（或早）多久；节点的网卡这段时间断过时说不能排除；
// 节点没有压力且其它 Pod 都正常就排除它；
// 什么信号都没有的说明只是事件成员
func whyOf(lane *model.ChainLane, node *nodeHealth) *model.EvidenceWhy {
	why := func(tone model.Tone, code string, params map[string]any) *model.EvidenceWhy {
		return &model.EvidenceWhy{Tone: tone, Phrase: model.NewPhrase(code, params), Source: "rules"}
	}
	switch {
	case lane.Blamed != nil:
		return whyBlamed(lane)
	case lane.Type == "dependency":
		return why(model.ToneOK, phrases.CodeWhyDependency, map[string]any{"via": lane.ViaName, "viaEnv": lane.ViaEnvironment})
	case lane.Role == model.ChainRoleRoot:
		// 次数与行上的「×N」同源：一个 K8s 事件对象会合并多次发生，按它的 count 相加
		killed := 0
		for _, m := range lane.Marks {
			if m.Kind == "oom_killed" || m.Kind == "killed" || m.Kind == "backoff" {
				killed += max(m.Count, 1)
			}
		}
		if killed > 0 {
			return why(model.ToneCrit, phrases.CodeWhyRootKilled, map[string]any{"count": killed})
		}
		return why(model.ToneCrit, phrases.CodeWhyRootFirst, nil)
	case lane.Type == "external" && lane.DelayFromRootSeconds != nil && *lane.DelayFromRootSeconds < 0:
		// 外部探测是从外面看到的症状，不是链上的一环：比源头早时写「先发现」，源头仍是集群里最早出问题的一环
		return why(model.ToneWarn, phrases.CodeWhyExternalFirst, map[string]any{"leadSeconds": -*lane.DelayFromRootSeconds})
	case lane.Role == model.ChainRolePropagated && lane.DelayFromRootSeconds != nil && *lane.DelayFromRootSeconds < 0:
		return why(model.ToneWarn, phrases.CodeWhyBeforeRoot, map[string]any{"leadSeconds": -*lane.DelayFromRootSeconds})
	case lane.Role == model.ChainRolePropagated && lane.DelayFromRootSeconds != nil:
		return why(model.ToneWarn, phrases.CodeWhyPropagated, map[string]any{"delaySeconds": *lane.DelayFromRootSeconds})
	case node != nil && node.nicDropped:
		return why(model.ToneWarn, phrases.CodeWhyNodeNICDropped, nil)
	case node != nil && !node.pressured && node.podsOK == node.podsTotal:
		return why(model.ToneOK, phrases.CodeWhyNodeRuledOut, map[string]any{"ok": node.podsOK})
	case lane.OnsetIndex == nil:
		return why(model.ToneOK, phrases.CodeWhyNoSignal, nil)
	}
	return nil
}
