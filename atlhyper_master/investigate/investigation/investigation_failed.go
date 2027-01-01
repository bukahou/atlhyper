// 调查没产出结论就结束了（预算用完、模型出错、超时、报告都被退回等）：每次在事件时间线记一条（重启不丢）。
// 调查结果里的 failed 与 lastFailure、重启后接着定自动调查时的「已定」都从这一条读
package investigation

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/truncate"
)

// recordTimeout 记失败用自己的时限：分析超时结束时，分析的 context 已经过期
const recordTimeout = 10 * time.Second

// failureOf 没查完的那一次：哪一步、怎么发起的（人点的还是自动）、原因（ai 的错误分类）、开始时刻、退回的情况
func failureOf(role, trigger, requestedBy, note string, startedAt time.Time, err error) aiops.InvestigationFailedDetail {
	f := aiops.InvestigationFailedDetail{
		InvestigationFailure: aiops.InvestigationFailure{Role: role, Trigger: trigger, Auto: trigger != aiops.TriggerManual, ErrorCode: ai.ErrorCode(err),
			StartedAt: startedAt.UTC(), RejectedParts: []string{}},
		RequestedBy: requestedBy, Note: note,
	}
	var rejected *ai.ReportRejectedError
	if errors.As(err, &rejected) {
		f.ReportRejections, f.RejectedParts = rejected.Rejections, rejectedParts(rejected.Issues)
	}
	return f
}

// failureRecorded 这次失败记不记：自动发起、AI 没配（角色没分配提供商）的不记——那是配置状态，不是一次没查完的调查；
// 后台分析自己的节流挡下的（冷却时间内、没等到空位）也不记——没有调模型，不是没查完，重启后也就不算已定
func failureRecorded(f aiops.InvestigationFailedDetail, err error) bool {
	if errors.Is(err, ai.ErrCooldown) || errors.Is(err, ai.ErrBackgroundBusy) {
		return false
	}
	return !(f.Auto && errors.Is(err, ai.ErrRoleNotAssigned))
}

// recordFailure 没查完的那一次写进事件时间线（时刻是结束的时候）；写不进只留日志。
// 报告都被退回的深度分析，被退回的各处随这一条存下（rejectedPoints）
func (e *Enricher) recordFailure(incidentID string, f aiops.InvestigationFailedDetail, err error) {
	if !failureRecorded(f, err) {
		return
	}
	f.Rejections = e.rejectedPoints(incidentID, f, err)
	ctx, cancel := context.WithTimeout(context.Background(), recordTimeout)
	defer cancel()
	detail, mErr := json.Marshal(f)
	if mErr != nil {
		log.Error("没查完的调查没写进时间线", "incident", incidentID, "err", mErr)
		return
	}
	entry := &database.AIOpsIncidentTimeline{IncidentID: incidentID, Timestamp: time.Now().UTC(), EventType: aiops.TimelineInvestigationFailed, Detail: string(detail)}
	if aErr := e.sources.incidentRepo.AddTimeline(ctx, entry); aErr != nil {
		log.Error("没查完的调查没写进时间线", "incident", incidentID, "code", f.ErrorCode, "err", aErr)
	}
}

// LatestAnalysisFailure 这起事件最近一次（按开始时刻）没查完的深度分析；没有为 nil。调查结果的 failed 与 lastFailure 从它读
func (e *Enricher) LatestAnalysisFailure(ctx context.Context, incidentID string) (*aiops.InvestigationFailedDetail, error) {
	failures, err := e.failuresOf(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	var latest *aiops.InvestigationFailedDetail
	for i := range failures {
		f := &failures[i]
		if f.Role == aiops.InvestigationRoleAnalysis && (latest == nil || !f.StartedAt.Before(latest.StartedAt)) {
			latest = f
		}
	}
	return latest, nil
}

// failuresOf 时间线里记下的各次没查完（读不出来的那一条跳过：它在时间线上按原文显示）
func (e *Enricher) failuresOf(ctx context.Context, incidentID string) ([]aiops.InvestigationFailedDetail, error) {
	rows, err := e.sources.incidentRepo.GetTimeline(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	var out []aiops.InvestigationFailedDetail
	for _, row := range rows {
		if row.EventType != aiops.TimelineInvestigationFailed {
			continue
		}
		f, err := aiops.ParseInvestigationFailed(row.Detail)
		if err != nil {
			log.Warn("时间线里没查完的调查读不出", "incident", incidentID, "id", row.ID, "err", err)
			continue
		}
		out = append(out, f)
	}
	return out, nil
}

// 随没查完的那一条存下的被退回各处：最多几处（超出时留最后的那些）、每处的原因最多几个字
const (
	maxStoredRejections = 40
	maxRejectionDetail  = 300
)

// rejectedPoints 报告都被退回而没查完时，每一次交报告被退回的各处（第几轮、位置、栏、类别、原因）：
// 取这一次深度分析在内存里的各步（失败时先落库再标结束，这时各步还在）；各步里没有时退回到错误里最后一次的各处（轮次记 0）。
// 别的失败为空数组。工具返回的摘要不存
func (e *Enricher) rejectedPoints(incidentID string, f aiops.InvestigationFailedDetail, err error) []aiops.InvestigationRejectedPoint {
	out := []aiops.InvestigationRejectedPoint{}
	var rejected *ai.ReportRejectedError
	if f.Role != aiops.InvestigationRoleAnalysis || !errors.As(err, &rejected) {
		return out
	}
	if job, ok := e.jobs.get(incidentID); ok && job.StartedAt.Equal(f.StartedAt) {
		for _, step := range job.Steps {
			for _, call := range step.ToolCalls {
				if call.Tool == report.ReportName || call.Tool == report.CodeFindingsToolName { // 代码两栏的退回与报告的同样列出
					out = appendPoints(out, step.Round, call.Issues)
				}
			}
		}
	}
	if len(out) == 0 {
		out = appendPoints(out, 0, rejected.Issues)
	}
	if len(out) > maxStoredRejections {
		out = out[len(out)-maxStoredRejections:]
	}
	return out
}

func appendPoints(out []aiops.InvestigationRejectedPoint, round int, issues []toolkit.ParamIssue) []aiops.InvestigationRejectedPoint {
	for _, is := range issues {
		section := is.Section
		if section == "" {
			section = report.SectionStructure
		}
		out = append(out, aiops.InvestigationRejectedPoint{Round: round, Field: is.Field, Section: section, Category: is.Category,
			Detail: truncate.Runes(is.Detail, maxRejectionDetail, "…")})
	}
	return out
}
