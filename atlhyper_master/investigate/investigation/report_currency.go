// atlhyper_master_v2/aiops/enricher/report_currency.go
// 一份报告按几点的情况查的、对事件现在的样子还成不成立：存报告时（调查要跑几分钟，这期间事件可能恢复或又开始新的一轮）、
// 自动深度分析沿用上一份时、把上一份写给模型看时，都按这里判
package investigation

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/atlhyper_master/store/database"
)

// reportSaveAttempts 存报告时事件刚好又变了，最多重判几次
const reportSaveAttempts = 3

// fromEarlierRound 按 asOf 的情况查的结论是不是上一轮的：早于这一轮的起点（起点不知道时不说是）
func fromEarlierRound(asOf, roundStart time.Time) bool {
	return aiops.IncidentEpisodes{RoundStartedAt: roundStart}.BeforeRound(asOf)
}

// recovered 事件已进入恢复观察或已关闭
func recovered(inc *database.AIOpsIncident) bool {
	return inc.State == string(aiops.StateRecovery) || inc.State == string(aiops.StateStable)
}

// outdatedBy 取证据时（then，asOf 那一刻）的样子与现在（now 与它的时间线）对不对得上：又开始了新的一轮、或那时还在异常中而现在恢复了；
// 对得上为空串。同一轮里恢复过又接着出问题的算对得上（同一个毛病反复）
func outdatedBy(then *database.AIOpsIncident, asOf time.Time, now *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) string {
	switch {
	case fromEarlierRound(asOf, roundStart(now, timeline)):
		return model.ReportOutdatedRecurred
	case recovered(now) && !recovered(then):
		return model.ReportOutdatedRecovered
	}
	return ""
}

// asOfNote 把一份以前的结论写给模型时附的一句：按几点的情况查的；那之后又开始了新的一轮、或事件已恢复的写明，不让它冒充现在的
func asOfNote(rep *database.AIReport, inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline, loc *time.Location) string {
	asOf := rep.AsOf()
	note := "按 " + modeltime.Stamp(asOf, loc) + " 的情况查的"
	round := roundStart(inc, timeline)
	if fromEarlierRound(asOf, round) || rep.Outdated == model.ReportOutdatedRecurred {
		return note + "；那之后事件恢复过、" + modeltime.Stamp(round, loc) + " 又开始了新的一轮：这是上一轮的结论，只供参考，不能当成这一轮的原因"
	}
	if end, ended := incident.ActiveWindow(timeline); recovered(inc) && ((ended && asOf.Before(end)) || rep.Outdated == model.ReportOutdatedRecovered) {
		return note + "；那之后事件已恢复"
	}
	return note
}

// createReport 存一份报告，记下存的那一刻事件还是不是取证据时的样子（Outdated）；current 为假时调用方不据此作废或建方案。
// 判断与写入之间没有空档：写入要求事件仍是判断时读到的样子，又变了就重判。读不到事件现在的样子时报告照存，按对不上处理
func (e *Enricher) createReport(ctx context.Context, report *database.AIReport, ev *incidentEvidence) (current bool, err error) {
	report.EvidenceAt = ev.readAt
	for range reportSaveAttempts {
		mark, outdated, err := e.standingOf(ctx, ev)
		if err != nil {
			log.Warn("存报告时没读到事件现在的样子，报告照存，不据此动方案", "incident", report.IncidentID, "err", err)
			return false, e.reportRepo.Create(ctx, report)
		}
		report.Outdated = outdated
		saved, err := e.reportRepo.CreateIfIncident(ctx, report, mark)
		if err != nil {
			return false, err
		}
		if saved {
			if outdated != "" {
				log.Info("调查跑着的时候事件变了，报告标明按几点的情况查的", "incident", report.IncidentID, "report", report.ID, "evidenceAt", ev.readAt.UTC(), "outdated", outdated)
			}
			return outdated == "", nil
		}
	}
	if report.Outdated == "" { // 每次重判完又变：说不上是哪一种，按又复发记
		report.Outdated = model.ReportOutdatedRecurred
	}
	return false, e.reportRepo.Create(ctx, report)
}

// currentRound 事件现在这一轮的起点
func (e *Enricher) currentRound(ctx context.Context, incidentID string) (time.Time, error) {
	now, err := e.incidentRepo.GetByID(ctx, incidentID)
	if err != nil {
		return time.Time{}, fmt.Errorf("读事件 %s: %w", incidentID, err)
	}
	if now == nil {
		return time.Time{}, fmt.Errorf("事件不存在: %s", incidentID)
	}
	timeline, err := e.incidentRepo.GetTimeline(ctx, incidentID)
	if err != nil {
		return time.Time{}, fmt.Errorf("读事件 %s 的时间线: %w", incidentID, err)
	}
	return roundStart(now, timeline), nil
}

// standingOf 事件现在的样子（写入时要求没变），与取证据时比对不对得上
func (e *Enricher) standingOf(ctx context.Context, ev *incidentEvidence) (database.IncidentMark, string, error) {
	now, err := e.incidentRepo.GetByID(ctx, ev.incident.ID)
	if err != nil {
		return database.IncidentMark{}, "", fmt.Errorf("读事件: %w", err)
	}
	if now == nil {
		return database.IncidentMark{}, "", fmt.Errorf("事件 %s 已不在", ev.incident.ID)
	}
	timeline, err := e.incidentRepo.GetTimeline(ctx, now.ID)
	if err != nil {
		return database.IncidentMark{}, "", fmt.Errorf("读时间线: %w", err)
	}
	return database.IncidentMark{ID: now.ID, State: now.State, Recurrence: now.Recurrence}, outdatedBy(ev.incident, ev.readAt, now, timeline), nil
}
