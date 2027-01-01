// 复盘起草（A4）：与深度分析同一份证据、同一个模型档，模型调用 submit_postmortem 交稿
package investigation

import (
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/model/apm"
)

// 起草以已有证据为主，轮次比调查少
const postmortemMaxRounds = 4

// DraftPostmortem 起草一份复盘（postmortem.Drafter）：证据（含方案的批准、执行与结果）+ 四个时间 + 最近一次深度分析的结论
func (e *Enricher) DraftPostmortem(ctx context.Context, incidentID string, times model.PostmortemTimes, by *toolbase.Actor) (*model.DraftedPostmortem, error) {
	ev, err := e.sources.AssembleIncidentContext(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	findings, basis, err := e.latestFindings(ctx, ev)
	if err != nil {
		return nil, err
	}
	box := &report.PostmortemBox{}
	result, err := e.aiService.Analyze(ctx, &ai.AnalyzeRequest{
		ClusterID:  ev.Incident.ClusterID,
		Role:       ai.RoleAnalysis,
		Agent:      apm.GenAIAgentPostmortem,
		IncidentID: incidentID,
		SystemPromptFor: func(offered func(string) bool) string {
			return prompts.BuildPostmortemPrompt(model.MaxPostmortemItems, ai.MaxToolCallsPerRound, report.PostmortemToolName, casefile.CodeReading(false), offered)
		},
		UserPrompt: e.forModel(prompts.BuildPostmortemUserPrompt(ev.PromptContext(0), e.postmortemTimes(times, ev.Incident.State), findings, e.notifyPolicyLines(ctx, ev.Incident.ClusterID, ev.Incident.Severity)) +
			e.sources.WritingLanguageLine(ctx)),
		MaxRounds: postmortemMaxRounds,
		Allow:     e.sources.AnalysisAllow,
		Channel:   toolbase.ChannelPostmortem,
		Actor:     e.requester(by),
		Via:       toolbase.ViaIncident(incidentID),
		TimeZone:  e.sources.DisplayZone(),
		Finish:    report.NewPostmortemTool(box, e.aiService.Tools().Names()...),
	})
	if err != nil {
		return nil, fmt.Errorf("起草复盘: %w", err)
	}
	if err := result.EndError(); err != nil {
		return nil, fmt.Errorf("起草复盘没有交上（%s）: %w", result.End, err)
	}
	got := box.Take()
	if got == nil {
		return nil, fmt.Errorf("%w：结束原因 %s 却没收到复盘稿", ai.ErrNoReport, result.End)
	}
	out := &model.DraftedPostmortem{Sections: got.Sections, ActionItems: got.Items(), Model: result.Model, EvidenceAt: ev.ReadAt}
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
			out.LostClosedAt = modeltime.Stamp(at, e.sources.DisplayZone())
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
func (e *Enricher) latestFindings(ctx context.Context, ev *casefile.IncidentEvidence) (string, *database.AIReport, error) {
	if e.sources.ReportRepo == nil {
		return "", nil, nil
	}
	reports, err := e.sources.ReportRepo.ListByIncident(ctx, ev.Incident.ID)
	if err != nil {
		return "", nil, fmt.Errorf("读分析报告: %w", err)
	}
	r := database.LatestReport(reports, ai.RoleAnalysis, nil)
	if r == nil {
		return "", nil, nil
	}
	head := "- " + casefile.AsOfNote(r, ev.Incident, ev.Timeline, e.sources.Location) + "\n"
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
	fmt.Fprintf(&b, "- %s\n", report.CauseLineForModel(f))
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
