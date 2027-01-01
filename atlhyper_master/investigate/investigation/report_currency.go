// 一份报告按几点的情况查的、对事件现在的样子还成不成立：存报告时（调查要跑几分钟，这期间事件可能恢复或又开始新的一轮）、
// 自动深度分析沿用上一份时，都按这里判；是不是上一轮的、恢复了没有见 casefile/context_round.go（把上一份写给模型看时也按它）
package investigation

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// reportSaveAttempts 存报告时事件刚好又变了，最多重判几次
const reportSaveAttempts = 3

// outdatedBy 取证据时（then，asOf 那一刻）的样子与现在（now 与它的时间线）对不对得上：又开始了新的一轮、或那时还在异常中而现在恢复了；
// 对得上为空串。同一轮里恢复过又接着出问题的算对得上（同一个毛病反复）
func outdatedBy(then *database.AIOpsIncident, asOf time.Time, now *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) string {
	switch {
	case casefile.FromEarlierRound(asOf, casefile.RoundStart(now, timeline)):
		return model.ReportOutdatedRecurred
	case casefile.Recovered(now) && !casefile.Recovered(then):
		return model.ReportOutdatedRecovered
	}
	return ""
}

// createReport 存一份报告，记下存的那一刻事件还是不是取证据时的样子（Outdated）；current 为假时调用方不据此作废或建方案。
// 判断与写入之间没有空档：写入要求事件仍是判断时读到的样子，又变了就重判。读不到事件现在的样子时报告照存，按对不上处理
func (e *Enricher) createReport(ctx context.Context, report *database.AIReport, ev *casefile.IncidentEvidence) (current bool, err error) {
	report.EvidenceAt = ev.ReadAt
	for range reportSaveAttempts {
		mark, outdated, err := e.standingOf(ctx, ev)
		if err != nil {
			log.Warn("存报告时没读到事件现在的样子，报告照存，不据此动方案", "incident", report.IncidentID, "err", err)
			return false, e.sources.ReportRepo.Create(ctx, report)
		}
		report.Outdated = outdated
		saved, err := e.sources.ReportRepo.CreateIfIncident(ctx, report, mark)
		if err != nil {
			return false, err
		}
		if saved {
			if outdated != "" {
				log.Info("调查跑着的时候事件变了，报告标明按几点的情况查的", "incident", report.IncidentID, "report", report.ID, "evidenceAt", ev.ReadAt.UTC(), "outdated", outdated)
			}
			return outdated == "", nil
		}
	}
	if report.Outdated == "" { // 每次重判完又变：说不上是哪一种，按又复发记
		report.Outdated = model.ReportOutdatedRecurred
	}
	return false, e.sources.ReportRepo.Create(ctx, report)
}

// currentRound 事件现在这一轮的起点
func (e *Enricher) currentRound(ctx context.Context, incidentID string) (time.Time, error) {
	now, err := e.sources.IncidentRepo.GetByID(ctx, incidentID)
	if err != nil {
		return time.Time{}, fmt.Errorf("读事件 %s: %w", incidentID, err)
	}
	if now == nil {
		return time.Time{}, fmt.Errorf("事件不存在: %s", incidentID)
	}
	timeline, err := e.sources.IncidentRepo.GetTimeline(ctx, incidentID)
	if err != nil {
		return time.Time{}, fmt.Errorf("读事件 %s 的时间线: %w", incidentID, err)
	}
	return casefile.RoundStart(now, timeline), nil
}

// standingOf 事件现在的样子（写入时要求没变），与取证据时比对不对得上
func (e *Enricher) standingOf(ctx context.Context, ev *casefile.IncidentEvidence) (database.IncidentMark, string, error) {
	now, err := e.sources.IncidentRepo.GetByID(ctx, ev.Incident.ID)
	if err != nil {
		return database.IncidentMark{}, "", fmt.Errorf("读事件: %w", err)
	}
	if now == nil {
		return database.IncidentMark{}, "", fmt.Errorf("事件 %s 已不在", ev.Incident.ID)
	}
	timeline, err := e.sources.IncidentRepo.GetTimeline(ctx, now.ID)
	if err != nil {
		return database.IncidentMark{}, "", fmt.Errorf("读时间线: %w", err)
	}
	return database.IncidentMark{ID: now.ID, State: now.State, Recurrence: now.Recurrence}, outdatedBy(ev.Incident, ev.ReadAt, now, timeline), nil
}
