package tools

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// AdviceToolName 在回答里列建议的工具：每条建议的依据与没查证过的那一点是单独的字段，页面分开写，不混在正文里
const AdviceToolName = "list_advice"

const (
	maxAdviceItems = 5
	maxAdviceText  = 200
)

type adviceParams struct {
	Items []model.AdviceItem `json:"items" jsonschema:"建议，最要紧的在前"`
}

func adviceTool() *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[adviceParams]{
		Name: AdviceToolName,
		Description: "在回答里列出建议（叫人去改、去做的事），页面按条显示：做什么、依据、哪一点没查证过。回答里有建议时用它列，正文里不再重复；没有建议不用调。" +
			"依据写这一次查到的数据；现在的值、默认值、改了会不会有用，没有查到数据的写进 unchecked。依据与没查证的不能都空着。",
		Permission:  toolkit.PermNone,
		Sensitivity: toolkit.S0Shape, // 方向是模型 → 页面，不读数据
		ChatOnly:    true,
		Refine: func(s *jsonschema.Schema) {
			items := s.Properties["items"]
			items.Types, items.Type = nil, "array"
			items.Description += fmt.Sprintf("（1 到 %d 条，每个字段不超过 %d 字）", maxAdviceItems, maxAdviceText)
		},
		Handler: func(_ context.Context, _ string, p adviceParams) (string, error) {
			if err := checkAdvice(p.Items); err != nil {
				return "", err
			}
			unchecked := 0
			for _, it := range p.Items {
				if it.Unchecked != "" {
					unchecked++
				}
			}
			return toolkit.WithFigure(fmt.Sprintf("已在回答里列出 %d 条建议，其中 %d 条写明有没查证过的地方", len(p.Items), unchecked), model.Figure{Kind: model.FigureKindAdvice, Advice: p.Items})
		},
	})
}

// checkAdvice 逐条检查；依据与没查证的都没写的退回：说不出依据就是没查证过
func checkAdvice(items []model.AdviceItem) error {
	var issues []toolkit.ParamIssue
	add := func(field, category, detail string) {
		issues = append(issues, toolkit.ParamIssue{Field: field, Category: category, Detail: detail})
	}
	switch n := len(items); {
	case n == 0:
		add("items", toolkit.IssueEmpty, "至少一条；没有建议就不用调")
	case n > maxAdviceItems:
		add("items", toolkit.IssueTooMany, fmt.Sprintf("最多 %d 条（有 %d 条），挑最要紧的", maxAdviceItems, n))
	}
	for i := range items {
		it := &items[i]
		it.Action, it.Basis, it.Unchecked = strings.TrimSpace(it.Action), strings.TrimSpace(it.Basis), strings.TrimSpace(it.Unchecked)
		at := fmt.Sprintf("items[%d]", i)
		if it.Action == "" {
			add(at+".action", toolkit.IssueEmpty, "不能为空")
		}
		if it.Basis == "" && it.Unchecked == "" {
			add(at+".unchecked", toolkit.IssueEmpty, "没有写依据，就要写明哪一点没有查证过")
		}
		for _, f := range []struct{ name, text string }{{"action", it.Action}, {"basis", it.Basis}, {"unchecked", it.Unchecked}} {
			if n := utf8.RuneCountInString(f.text); n > maxAdviceText {
				add(at+"."+f.name, toolkit.IssueTooLong, fmt.Sprintf("超过 %d 字（有 %d 字）", maxAdviceText, n))
			}
		}
	}
	if len(issues) > 0 {
		return &toolkit.ParamIssuesError{Issues: issues}
	}
	return nil
}
