// atlhyper_master_v2/aiops/enricher/postmortem.go
// 复盘起草（A4）：与深度分析同一份证据、同一个模型档，模型调用 submit_postmortem 交稿
package investigation

import (
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/model/apm"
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

// DraftPostmortem 起草一份复盘（postmortem.Drafter）：证据（含方案的批准、执行与结果）+ 四个时间 + 最近一次深度分析的结论
func (e *Enricher) DraftPostmortem(ctx context.Context, incidentID string, times model.PostmortemTimes, by *toolbase.Actor) (*model.DraftedPostmortem, error) {
	ev, err := e.assembleIncidentContext(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	findings, basis, err := e.latestFindings(ctx, ev)
	if err != nil {
		return nil, err
	}
	box := &postmortemBox{}
	result, err := e.aiService.Analyze(ctx, &ai.AnalyzeRequest{
		ClusterID:  ev.incident.ClusterID,
		Role:       ai.RoleAnalysis,
		Agent:      apm.GenAIAgentPostmortem,
		IncidentID: incidentID,
		SystemPromptFor: func(offered func(string) bool) string {
			return prompts.BuildPostmortemPrompt(model.MaxPostmortemItems, ai.MaxToolCallsPerRound, PostmortemToolName, codeReading(false), offered)
		},
		UserPrompt: e.forModel(prompts.BuildPostmortemUserPrompt(ev.promptContext(0), e.postmortemTimes(times, ev.incident.State), findings, e.notifyPolicyLines(ctx, ev.incident.ClusterID, ev.incident.Severity)) +
			e.writingLanguageLine(ctx)),
		MaxRounds: postmortemMaxRounds,
		Allow:     e.analysisAllow,
		Channel:   toolbase.ChannelPostmortem,
		Actor:     e.requester(by),
		Via:       toolbase.ViaIncident(incidentID),
		TimeZone:  e.displayZone(),
		Finish:    newPostmortemTool(box, e.aiService.Tools().Names()...),
	})
	if err != nil {
		return nil, fmt.Errorf("起草复盘: %w", err)
	}
	if err := result.EndError(); err != nil {
		return nil, fmt.Errorf("起草复盘没有交上（%s）: %w", result.End, err)
	}
	got := box.take()
	if got == nil {
		return nil, fmt.Errorf("%w：结束原因 %s 却没收到复盘稿", ai.ErrNoReport, result.End)
	}
	out := &model.DraftedPostmortem{Sections: got.Sections, ActionItems: got.items(), Model: result.Model, EvidenceAt: ev.readAt}
	if basis != nil {
		out.ReportID = basis.ID
	}
	return out, nil
}

// postmortemTimes 四个时间交给模型的写法：失联关闭的时刻按显示时区写；state 是事件现在的状态（还在恢复观察的另外写明）
func (e *Enricher) postmortemTimes(times model.PostmortemTimes, state string) prompts.PostmortemTimes {
	out := prompts.PostmortemTimes{Detect: times.DetectSeconds, Notify: times.NotifySeconds, Ack: times.AckSeconds, Recover: times.RecoverSeconds,
		Observing: state == string(aiops.StateRecovery)}
	if times.LostClosedAt != nil {
		if at, err := time.Parse(time.RFC3339, *times.LostClosedAt); err == nil {
			out.LostClosedAt = modeltime.Stamp(at, e.displayZone())
		} else {
			out.LostClosedAt = *times.LostClosedAt
		}
	}
	return out
}

// notifyPolicyLines 这起事件适用的通知策略；没接上或读不到时为 nil（用户消息里写明读不到）
func (e *Enricher) notifyPolicyLines(ctx context.Context, clusterID, severity string) []string {
	if e.notifyPolicy == nil {
		return nil
	}
	lines, err := e.notifyPolicy.DescribeIncidentPolicy(ctx, clusterID, severity)
	if err != nil {
		log.Warn("读取通知策略失败，复盘材料里写明读不到", "cluster", clusterID, "err", err)
		return nil
	}
	return lines
}

// latestFindings 最近一次深度分析的结论，写成给人读的几行（⛔ 不给 JSON：字段名会被抄进复盘正文），第一行是按几点的情况查的；
// 旧的文字报告给根因那段。没有为空串、报告为 nil
func (e *Enricher) latestFindings(ctx context.Context, ev *incidentEvidence) (string, *database.AIReport, error) {
	if e.reportRepo == nil {
		return "", nil, nil
	}
	reports, err := e.reportRepo.ListByIncident(ctx, ev.incident.ID)
	if err != nil {
		return "", nil, fmt.Errorf("读分析报告: %w", err)
	}
	r := database.LatestReport(reports, ai.RoleAnalysis, nil)
	if r == nil {
		return "", nil, nil
	}
	head := "- " + asOfNote(r, ev.incident, ev.timeline, e.location) + "\n"
	if r.Findings == "" {
		return head + "- 根因：" + r.RootCauseAnalysis + "\n", r, nil
	}
	var f model.InvestigationFindings
	if err := json.Unmarshal([]byte(r.Findings), &f); err != nil {
		return "", nil, fmt.Errorf("报告 %d 的结论: %w", r.ID, err)
	}
	return head + findingsText(f), r, nil
}

// findingsText 调查结论写成几行：总结、原因与把握、证实 / 排除 / 还不确定（各带依据）
func findingsText(f model.InvestigationFindings) string {
	var b strings.Builder
	if f.Summary != "" {
		fmt.Fprintf(&b, "- 总结：%s\n", f.Summary)
	}
	fmt.Fprintf(&b, "- %s\n", causeLineForModel(f))
	for _, group := range []struct {
		label  string
		points []model.InvestigationPoint
	}{{"证实了", f.Confirmed}, {"排除了", f.RuledOut}, {"还不确定", f.Open}} {
		for _, p := range group.points {
			if p.Basis == "" {
				fmt.Fprintf(&b, "- %s：%s\n", group.label, p.Statement)
				continue
			}
			fmt.Fprintf(&b, "- %s：%s（%s）\n", group.label, p.Statement, p.Basis)
		}
	}
	return b.String()
}
