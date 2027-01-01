// 交复盘稿的工具：模型按结构交，服务端用与人改复盘同一套规则检查，不合格的逐处退回
package investigation

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// PostmortemToolName 交复盘稿的工具
const PostmortemToolName = "submit_postmortem"

type postmortemItem struct {
	Text string `json:"text" jsonschema:"一件具体的事，能交给一个人去做"`
}

type postmortemParams struct {
	Sections    model.PostmortemSections `json:"sections"`
	ActionItems []postmortemItem         `json:"actionItems" jsonschema:"后续要做的，按重要性排"`
}

type postmortemBox struct {
	mu  sync.Mutex
	got *postmortemParams
}

func (b *postmortemBox) take() *postmortemParams {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.got
}

// newPostmortemTool 交复盘稿的工具；toolNames 工具注册表里的名字（正文里出现就退回）
func newPostmortemTool(box *postmortemBox, toolNames ...string) *toolkit.Tool {
	names := append(slices.Clone(toolNames), PostmortemToolName)
	return toolkit.MustDefine(toolkit.Spec[postmortemParams]{
		Name:        PostmortemToolName,
		Description: "复盘写完后调用它交稿（只交一次；之后不再调用别的工具）。只写有依据的内容；用与提示词相同的语言写。",
		Permission:  toolkit.PermNone,
		Sensitivity: toolkit.S0Shape, // 方向是模型 → 服务端，不读数据
		Refine: func(s *jsonschema.Schema) {
			text, item, items := model.MaxPostmortemText, 300, model.MaxPostmortemItems
			sec := s.Properties["sections"]
			for _, f := range []string{"summary", "impact", "rootCause", "recovery"} {
				sec.Properties[f].MaxLength = &text
			}
			sec.Properties["improvements"].MaxItems = &items
			sec.Properties["improvements"].Items.MaxLength = &item
			s.Properties["actionItems"].MaxItems = &items
			s.Properties["actionItems"].Items.Properties["text"].MaxLength = &item
		},
		Handler: func(_ context.Context, _ string, p postmortemParams) (string, error) {
			// 与人改复盘同一套校验；不合格退回让模型改（⛔ 不悄悄截断）
			if err := p.Sections.Validate(); err != nil {
				return "", fmt.Errorf("%w：%v", toolkit.ErrInvalidParams, err)
			}
			if err := model.ValidateActionItems(p.items()); err != nil {
				return "", fmt.Errorf("%w：%v", toolkit.ErrInvalidParams, err)
			}
			if issues := p.toolNameIssues(names); len(issues) > 0 {
				return "", &toolkit.ParamIssuesError{Issues: issues}
			}
			box.mu.Lock()
			defer box.mu.Unlock()
			box.got = &p
			return "复盘稿已收到。", nil
		},
	})
}

// toolNameIssues 复盘各段正文里出现的工具名，一处一条
func (p *postmortemParams) toolNameIssues(names []string) []toolkit.ParamIssue {
	var out []toolkit.ParamIssue
	check := func(field, v string) {
		for _, name := range toolkit.MentionedNames(v, names) {
			out = append(out, toolkit.ParamIssue{Field: field, Category: toolkit.IssueInvalidValue, Detail: toolNameDetail(name), Value: name})
		}
	}
	s := p.Sections
	check("sections.summary", s.Summary)
	check("sections.impact", s.Impact)
	check("sections.rootCause", s.RootCause)
	check("sections.recovery", s.Recovery)
	for i, v := range s.Improvements {
		check(fmt.Sprintf("sections.improvements[%d]", i), v)
	}
	for i, it := range p.ActionItems {
		check(fmt.Sprintf("actionItems[%d].text", i), it.Text)
	}
	return out
}

func (p *postmortemParams) items() []model.PostmortemActionItem {
	out := make([]model.PostmortemActionItem, len(p.ActionItems))
	for i, it := range p.ActionItems {
		out[i] = model.PostmortemActionItem{Text: it.Text}
	}
	return out
}
