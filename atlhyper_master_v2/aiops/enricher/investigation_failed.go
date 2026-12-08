// atlhyper_master_v2/aiops/enricher/investigation_failed.go
// 调查没产出结论就结束了（预算用完、模型出错、超时、报告都被退回等）：每次在事件时间线记一条（重启不丢）。
// 调查结果里的 failed 与 lastFailure、重启后接着定自动调查时的「已定」都从这一条读
package enricher

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
)

// recordTimeout 记失败用自己的时限：分析超时结束时，分析的 context 已经过期
const recordTimeout = 10 * time.Second

// failureOf 没查完的那一次：哪一步、怎么发起的（人点的还是自动）、原因（ai 的错误分类）、开始时刻、退回的情况
func failureOf(role, trigger, requestedBy, note string, startedAt time.Time, err error) aiops.InvestigationFailedDetail {
	f := aiops.InvestigationFailedDetail{
		InvestigationFailure: aiops.InvestigationFailure{Role: role, Trigger: trigger, Auto: trigger != TriggerManual, ErrorCode: ai.ErrorCode(err),
			StartedAt: startedAt.UTC(), RejectedParts: []string{}},
		RequestedBy: requestedBy, Note: note,
	}
	var rejected *ai.ReportRejectedError
	if errors.As(err, &rejected) {
		f.ReportRejections, f.RejectedParts = rejected.Rejections, rejectedParts(rejected.Issues)
	}
	return f
}

// failureRecorded 这次失败记不记：自动发起、AI 没配（角色没分配提供商）的不记——那是配置状态，不是一次没查完的调查
func failureRecorded(f aiops.InvestigationFailedDetail, err error) bool {
	return !(f.Auto && errors.Is(err, ai.ErrRoleNotAssigned))
}

// recordFailure 没查完的那一次写进事件时间线（时刻是结束的时候）；写不进只留日志
func (e *Enricher) recordFailure(incidentID string, f aiops.InvestigationFailedDetail, err error) {
	if !failureRecorded(f, err) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), recordTimeout)
	defer cancel()
	detail, mErr := json.Marshal(f)
	if mErr != nil {
		log.Error("没查完的调查没写进时间线", "incident", incidentID, "err", mErr)
		return
	}
	entry := &database.AIOpsIncidentTimeline{IncidentID: incidentID, Timestamp: time.Now().UTC(), EventType: aiops.TimelineInvestigationFailed, Detail: string(detail)}
	if aErr := e.incidentRepo.AddTimeline(ctx, entry); aErr != nil {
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
	rows, err := e.incidentRepo.GetTimeline(ctx, incidentID)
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
