package model

import (
	"strings"
	"time"
)

// 初步看法看不看得出最可能是什么（QuickLookFindings.Verdict）
const (
	QuickLookLikely  = "likely"  // 看得出，写在 Likely 里
	QuickLookUnclear = "unclear" // 手上的数还看不出
)

// QuickLookFindings 事件一开自动写的初步看法，模型按这个结构交（交的工具见 investigation 的 submit_quick_look，参数 schema 由它生成）。
// 只看了开事件时手上的数，没有逐条查证，不是调查结论
type QuickLookFindings struct {
	Verdict string   `json:"verdict" jsonschema:"材料里看不看得出最可能的原因：likely 看得出，unclear 还看不出"`
	Likely  string   `json:"likely" jsonschema:"最可能是什么，只写一句：写原因，不把标题里已经有的现象再说一遍；还看不出时交空串"`
	Basis   []string `json:"basis" jsonschema:"为什么这么看，每条一句，写材料里查得到的数据；标题里已经写了的数与时刻不重复；没有就交空数组"`
	Missing string   `json:"missing" jsonschema:"还差什么没查，只写一句：最该先看的那一样；没有就交空串"`
}

// CauseOfQuickLook 初步看法 → 一句：看得出的写最可能的那一句，看不出的只有状态
func CauseOfQuickLook(f QuickLookFindings) IncidentCause {
	if f.Verdict == QuickLookUnclear {
		return IncidentCause{State: InvestigationStateQuickUnclear}
	}
	return IncidentCause{State: InvestigationStateQuick, Statement: f.Likely}
}

// NewQuickLook 给页面看的初步看法：按结构交的给几样，以前存的（structured 为假）只有原文 cause 与 summary
func NewQuickLook(at time.Time, f QuickLookFindings, structured bool, cause, summary string) *InvestigationQuickLook {
	out := &InvestigationQuickLook{At: at.UTC().Format(time.RFC3339), Basis: []string{}}
	if !structured {
		out.Text = linesApart(cause + "\n" + summary)
		return out
	}
	out.Verdict, out.Likely, out.Missing = f.Verdict, f.Likely, f.Missing
	if f.Basis != nil {
		out.Basis = f.Basis
	}
	return out
}

// linesApart 原文的每一行各成一段（Markdown 里单个换行会被并成一行）；行首的缩进留着，小节下面的条目才不会散
func linesApart(text string) string {
	var lines []string
	for line := range strings.Lines(text) {
		if line = strings.TrimRight(line, " \t\r\n"); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n\n")
}
