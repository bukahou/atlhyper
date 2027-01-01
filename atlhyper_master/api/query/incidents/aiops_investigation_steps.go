package incidents

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/scrub"
	"AtlHyper/model/command"
)

// 调查的各步：报告里存的与进行中的记录同一形状，按看的人现在的权限与保留期裁剪后摊平成一步一个工具

// 步骤摘要的长度上限（详情留在报告里）
const stepSummaryMax = 200

// investigationSteps 报告里存的调查步骤（每轮几次工具调用）摊平成一步一个工具
func investigationSteps(raw string, createdAt time.Time, view stepView) ([]model.InvestigationStep, error) {
	out := []model.InvestigationStep{}
	if raw == "" {
		return out, nil
	}
	var rounds []stepRound
	if err := json.Unmarshal([]byte(raw), &rounds); err != nil {
		return nil, err
	}
	return view.flatten(rounds, createdAt), nil
}

// stepRound 一轮调查（报告里存的 JSON 与进行中的记录同一形状）
type stepRound struct {
	Round     int        `json:"round"`
	ToolCalls []stepCall `json:"toolCalls"`
}

type stepCall struct {
	Tool          string                `json:"tool"`
	Params        string                `json:"params"`
	ResultSummary string                `json:"resultSummary"`
	Issues        []toolkit.ParamIssue  `json:"issues"`
	Access        *toolkit.Access       `json:"access"`
	Label         string                `json:"label"`
	Withheld      *model.AIToolWithheld `json:"withheld"`
	Redactions    []scrub.Count         `json:"redactions"`
	Narrowed      *command.Narrowing    `json:"narrowed"`
}

// runningRounds 进行中的分析已完成的各轮
func runningRounds(job investigation.AnalysisJob) []stepRound {
	rounds := make([]stepRound, 0, len(job.Steps))
	for _, st := range job.Steps {
		r := stepRound{Round: st.Round}
		for _, c := range st.ToolCalls {
			r.ToolCalls = append(r.ToolCalls, stepCall{Tool: c.Tool, Params: c.Params, ResultSummary: c.ResultSummary, Issues: c.Issues,
				Access: c.Access, Label: c.Label, Withheld: c.Withheld, Redactions: c.Redactions, Narrowed: c.Narrowed})
		}
		rounds = append(rounds, r)
	}
	return rounds
}

// stepView 读回调查步骤的规则：与对话消息同一份（investigate/ai/toolbase.ViewPolicy），按看的人现在的权限与保留期裁
type stepView struct {
	policy toolbase.ViewPolicy
	allow  toolkit.PermissionCheck
	now    time.Time
	target func(params string) string // nil = toolkit.CallTarget
}

// summaryOf 一步的结果摘要按规则裁剪后的样子（被裁时摘要为空、带原因）。
// 没有 access 的旧记录（迁移前进行中的那一份）按没存处理（失败即关）
func (v stepView) summaryOf(c stepCall, createdAt time.Time) (string, *model.AIToolWithheld) {
	st := toolbase.Stored{Content: c.ResultSummary, Label: c.Label, Withheld: c.Withheld, CreatedAt: createdAt}
	if c.Access != nil {
		st.Access = *c.Access
	} else if st.Withheld == nil {
		st.Withheld = &toolbase.Withheld{Reason: toolbase.WithheldSensitivity, Label: c.Label}
	}
	viewed := v.policy.View(st, v.allow, v.now)
	return viewed.Content, viewed.Withheld
}

// targetOf 一步「看的是什么」：接了名字来源时对象只是错误指纹的换成这种错误的名字
func (v stepView) targetOf(params string) string {
	if v.target != nil {
		return v.target(params)
	}
	return toolkit.CallTarget(params)
}

// stepTargets 调查步骤「看的是什么」：对象只是错误指纹时，在事件所在的集群里换成这种错误的名字（集群第一次用到时才取）
func (q *AIOpsQuery) stepTargets(ctx context.Context, incidentID string) func(params string) string {
	if q.ErrorNames == nil || q.aiopsEngine == nil {
		return nil
	}
	cluster, looked := "", false
	return func(params string) string {
		return toolkit.CallTargetNamed(params, func(fp string) (string, bool) {
			if !looked {
				looked = true
				d, err := q.aiopsEngine.GetIncidentDetail(ctx, incidentID)
				if err != nil {
					aiopsLog.Warn("读事件失败，调查步骤里的错误只写指纹", "incident", incidentID, "err", err)
				}
				if d != nil {
					cluster = d.ClusterID
				}
			}
			if cluster == "" {
				return "", false
			}
			return q.ErrorNames.ErrorGroupName(ctx, cluster, fp)
		})
	}
}

// flatten 每轮几次工具调用摊平成一步一个工具
func (v stepView) flatten(rounds []stepRound, createdAt time.Time) []model.InvestigationStep {
	out := []model.InvestigationStep{}
	for _, r := range rounds {
		for _, c := range r.ToolCalls {
			text, withheld := v.summaryOf(c, createdAt)
			summary := []rune(text)
			if len(summary) > stepSummaryMax {
				summary = append(summary[:stepSummaryMax], '…')
			}
			step := model.InvestigationStep{Round: r.Round, Tool: c.Tool, Target: v.targetOf(c.Params), Summary: string(summary), Withheld: withheld,
				Changes: []model.InvestigationSubmittedChange{}, Rejections: []model.InvestigationRejection{}, Redacted: scrub.Total(c.Redactions), Narrowed: c.Narrowed}
			if c.Tool == report.ReportName {
				step.Changes = report.SubmittedChanges(c.Params)
			}
			for _, is := range c.Issues {
				step.Rejections = append(step.Rejections, model.InvestigationRejection{Field: is.Field, Category: is.Category, Detail: is.Detail})
			}
			out = append(out, step)
		}
	}
	return out
}

// rejections 被退回各处按看的人现在的权限给：原因（程序转述的模型交的值、集群里的对象名）与调查结论同一个权限，
// 没有时只给位置、栏、类别；allow 为 nil 时一律裁
func (v stepView) rejections(points []aiops.InvestigationRejectedPoint) []aiops.InvestigationRejectedPoint {
	if v.allow != nil && v.allow(model.InvestigationPermission) {
		return slices.Clone(points)
	}
	return aiops.WithoutRejectionText(points)
}
