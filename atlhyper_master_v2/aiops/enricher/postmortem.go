// atlhyper_master_v2/aiops/enricher/postmortem.go
// 复盘起草（A4）：与深度分析同一份证据、同一个模型档，模型调用 submit_postmortem 交稿
package enricher

import (
	"context"
	"fmt"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// PostmortemToolName 交复盘稿的工具
const PostmortemToolName = "submit_postmortem"

// 起草以已有证据为主，轮次比调查少
const postmortemMaxRounds = 4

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

func newPostmortemTool(box *postmortemBox) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[postmortemParams]{
		Name:        PostmortemToolName,
		Description: "复盘写完后调用它交稿（只交一次；之后不再调用别的工具）。只写有依据的内容；用与提示词相同的语言写。",
		Permission:  toolkit.PermNone,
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
			box.mu.Lock()
			defer box.mu.Unlock()
			box.got = &p
			return "复盘稿已收到。", nil
		},
	})
}

func (p *postmortemParams) items() []model.PostmortemActionItem {
	out := make([]model.PostmortemActionItem, len(p.ActionItems))
	for i, it := range p.ActionItems {
		out[i] = model.PostmortemActionItem{Text: it.Text}
	}
	return out
}

// DraftPostmortem 起草一份复盘（postmortem.Drafter）：证据 + 四个时间 + 最近一次深度分析的结论
func (e *Enricher) DraftPostmortem(ctx context.Context, incidentID string, times model.PostmortemTimes) (*model.DraftedPostmortem, error) {
	ev, err := e.assembleIncidentContext(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	findings, err := e.latestFindings(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	box := &postmortemBox{}
	result, err := e.aiService.Analyze(ctx, &ai.AnalyzeRequest{
		ClusterID:    ev.incident.ClusterID,
		Role:         ai.RoleAnalysis,
		Agent:        apm.GenAIAgentPostmortem,
		IncidentID:   incidentID,
		SystemPrompt: prompts.BuildPostmortemPrompt(model.MaxPostmortemItems, ai.MaxToolCallsPerRound),
		UserPrompt: prompts.BuildPostmortemUserPrompt(ev.promptContext(0), prompts.PostmortemTimes{
			Detect: times.DetectSeconds, Notify: times.NotifySeconds, Ack: times.AckSeconds, Recover: times.RecoverSeconds}, findings),
		MaxRounds: postmortemMaxRounds,
		Allow:     e.analysisAllow,
		Finish:    newPostmortemTool(box),
	})
	if err != nil {
		return nil, fmt.Errorf("起草复盘: %w", err)
	}
	got := box.take()
	if got == nil {
		return nil, fmt.Errorf("%w：没有交复盘稿（%d 次工具调用）", ai.ErrNoReport, result.ToolCalls)
	}
	return &model.DraftedPostmortem{Sections: got.Sections, ActionItems: got.items(), Model: result.Model}, nil
}

// latestFindings 最近一次带结构化结论的深度分析（JSON 原样给模型）；没有为空串
func (e *Enricher) latestFindings(ctx context.Context, incidentID string) (string, error) {
	if e.reportRepo == nil {
		return "", nil
	}
	reports, err := e.reportRepo.ListByIncident(ctx, incidentID)
	if err != nil {
		return "", fmt.Errorf("读分析报告: %w", err)
	}
	for _, r := range reports { // 按时间倒序：第一条就是最近的
		if r.Role == ai.RoleAnalysis && r.Findings != "" {
			return r.Findings, nil
		}
	}
	return "", nil
}
