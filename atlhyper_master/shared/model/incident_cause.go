package model

import (
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// IncidentCause 一起事件的「为什么」，只放得下一两句的地方用（事件列表、总览）：查到哪一步、原因那一句、还差什么
type IncidentCause struct {
	// State 查到哪一步（InvestigationState*）
	State string `json:"state"`
	// Statement 原因的第一句：查清了的写查清的那一样，没查清的写最可能的；没有、看的人没有权限为空串
	Statement string `json:"statement"`
	// Gap 没查清的还差什么；都查清了、看的人没有权限为空串
	Gap string `json:"gap"`
}

// IncidentRow 列表的一行：事件，与它的「为什么」（没有权限看结论的只有查到哪一步）
type IncidentRow struct {
	*aiops.Incident
	Cause *IncidentCause `json:"cause"`
	// Repeat 只看反复出现的时：这个对象的这种事一共出过几次；别的时候不给
	Repeat *aiops.IncidentRepeat `json:"repeat,omitempty"`
	// EnvGroup 事件列表里：属于哪一组环境（apm.EnvGroupOf）；节点这类不分环境的不给
	EnvGroup string `json:"envGroup,omitempty"`
	// Folded 事件列表里：和这一起合成一行的几起（FoldedOf）；没有别的时不给
	Folded []IncidentFoldMember `json:"folded,omitempty"`
}

// WithoutText 看的人没有权限看结论：只留查到哪一步
func (c *IncidentCause) WithoutText() *IncidentCause {
	if c == nil {
		return nil
	}
	return &IncidentCause{State: c.State}
}

// CauseOf 一份结论 → 一两句；structured 为假的是以前的文字报告，只有原因那一段
func CauseOf(f InvestigationFindings, structured bool) IncidentCause {
	out := IncidentCause{State: f.Conclusion(structured), Statement: f.RootCause.Statement}
	if f.Causes != nil {
		lead := f.Causes.Lead()
		out.Statement, out.Gap = lead.Statement, lead.Gap
	} else if out.State == InvestigationStateUnclear && len(f.Open) > 0 {
		out.Gap = f.Open[0].Statement
	}
	if out.Statement == "" {
		out.Statement = f.Summary
	}
	out.Statement, out.Gap = FirstSentence(out.Statement), FirstSentence(out.Gap)
	return out
}

// FirstSentence 第一句：到第一个句号、问号或叹号为止；文件名、版本号里的点不算句号
func FirstSentence(text string) string {
	text = strings.TrimSpace(text)
	for i, r := range text {
		end := i + len(string(r))
		switch r {
		case '。', '！', '？', '\n':
			return strings.TrimSpace(strings.TrimRight(text[:end], "。\n"))
		case '.', '!', '?':
			if end < len(text) && text[end] == ' ' {
				return text[:end]
			}
		}
	}
	return text
}
