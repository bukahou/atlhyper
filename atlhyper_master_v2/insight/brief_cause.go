package insight

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// findingPhrases 总览里调查定的原因（只给有 ai.analyze 的人）；没查完、只有旧的文字报告时为空。
// 原因分两栏的只说一样并写明是哪一样（model.InvestigationCauses.Lead）；以前只有一句的照旧那一句。
// 结论早于这一轮的起点（复发后还没重新调查）时写明是上一轮（几点）的、这一轮还没有结论；详情读不到（不知道这一轮从哪起）时不写这一层
func findingPhrases(inv *model.IncidentInvestigation, detail *aiops.IncidentDetail) []model.Phrase {
	if inv == nil || inv.Status != model.InvestigationDone || !inv.Structured {
		return nil
	}
	at, err := time.Parse(time.RFC3339, inv.StartedAt)
	earlier := err == nil && detail != nil && detail.BeforeRound(at)
	if c := inv.Findings.Causes; c != nil {
		out := []model.Phrase{}
		if earlier {
			out = append(out, model.NewPhrase(CodeBriefIncidentCauseEarlier, map[string]any{"at": inv.StartedAt}))
		}
		return append(out, causePhrase(c.Lead()))
	}
	statement := inv.Findings.RootCause.Statement
	switch {
	case statement == "":
		return nil
	case earlier:
		return []model.Phrase{model.NewPhrase(CodeBriefIncidentInvestigationEarlier, map[string]any{"statement": statement, "at": inv.StartedAt})}
	}
	return []model.Phrase{model.NewPhrase(CodeBriefIncidentInvestigation, map[string]any{"statement": statement})}
}

func causePhrase(lead model.InvestigationLead) model.Phrase {
	code := CodeBriefIncidentCauseLikely
	switch {
	case lead.Kind == model.CauseKindRoot:
		code = CodeBriefIncidentRootCause
	case lead.Kind == model.CauseKindDirect:
		code = CodeBriefIncidentDirectCause
	case lead.Statement == "":
		return model.NewPhrase(CodeBriefIncidentCauseGap, map[string]any{"gap": lead.Gap})
	}
	return model.NewPhrase(code, map[string]any{"statement": lead.Statement})
}
