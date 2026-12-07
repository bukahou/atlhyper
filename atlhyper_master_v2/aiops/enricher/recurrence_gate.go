// atlhyper_master_v2/aiops/enricher/recurrence_gate.go
// 复发时的自动调查节流：同一起事件自动调查过，复发后再升级不整套重跑（后台分析与它带出的深度分析都不跑）。
// 次数与上次的时刻、当时的严重度与成员数都从库里的报告算（重启不丢）；人点的重新调查不经这里
package enricher

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// autoRunWindow 「24 小时内最多自动调查几次」的窗口
const autoRunWindow = 24 * time.Hour

// autoRun 一次自动调查（库里一份自动触发的后台分析报告）：什么时候、当时事件的严重度与成员数（旧报告为空串 / 0）
type autoRun struct {
	at       time.Time
	severity string
	members  int
}

// autoRunsOf 报告里的自动调查（新 → 旧）：只认自动触发的后台分析，它带出的深度分析算同一次
func autoRunsOf(reports []*database.AIReport) []autoRun {
	var out []autoRun
	for _, r := range reports {
		if r.Role != "background" || (r.Trigger != TriggerIncidentCreated && r.Trigger != TriggerStateEscalated) {
			continue
		}
		out = append(out, autoRun{at: r.CreatedAt, severity: r.IncidentSeverity, members: r.IncidentMembers})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at.After(out[j].at) }) // 库里按时间倒序给；这里不依赖它
	return out
}

// recurrenceSkip 复发时这次要不要跳过自动调查：返回原因（空串 = 照常查）与上次自动调查。
// 严重度比上次调查时高、或成员比上次多：照常查；否则距上次不到 AutoReinvestigateAfterSeconds、或 24 小时内已有
// AutoInvestigationsPerDay 次就跳过。上次的严重度或成员数不知道（旧报告）时不算升高或变多
func recurrenceSkip(now time.Time, runs []autoRun, sev string, members int) (string, autoRun) {
	if len(runs) == 0 {
		return "", autoRun{}
	}
	last := runs[0]
	raised := last.severity != "" && severity.Rank(sev) > severity.Rank(last.severity)
	grew := last.members > 0 && members > last.members
	if raised || grew {
		return "", last
	}
	if now.Sub(last.at) < time.Duration(model.AutoReinvestigateAfterSeconds)*time.Second {
		return aiops.InvestigationSkipInterval, last
	}
	if recentRuns(now, runs) >= model.AutoInvestigationsPerDay {
		return aiops.InvestigationSkipDailyCap, last
	}
	return "", last
}

// recentRuns 24 小时内的自动调查次数
func recentRuns(now time.Time, runs []autoRun) int {
	n := 0
	for _, r := range runs {
		if now.Sub(r.at) < autoRunWindow {
			n++
		}
	}
	return n
}

// skipRecurrence 复发后的这次自动调查要不要跳过；跳过时在事件时间线记一条（为什么、上次在几点）。
// 读不到报告或成员时照常查（只留日志）：漏查一起事件比多花一次调查更糟
func (e *Enricher) skipRecurrence(ctx context.Context, evt triggerEvent) bool {
	if e.reportRepo == nil {
		return false
	}
	reports, err := e.reportRepo.ListByIncident(ctx, evt.IncidentID)
	if err != nil {
		log.Warn("读这起事件的调查记录失败，复发照常自动调查", "incident", evt.IncidentID, "err", err)
		return false
	}
	entities, err := e.incidentRepo.GetEntities(ctx, evt.IncidentID)
	if err != nil {
		log.Warn("读这起事件的成员失败，复发照常自动调查", "incident", evt.IncidentID, "err", err)
		return false
	}
	now := time.Now()
	runs := autoRunsOf(reports)
	reason, last := recurrenceSkip(now, runs, evt.Severity, len(entities))
	if reason == "" {
		return false
	}
	skip := aiops.InvestigationSkip{Reason: reason, LastAt: last.at.UTC(), Runs: recentRuns(now, runs),
		AfterSeconds: model.AutoReinvestigateAfterSeconds, PerDay: model.AutoInvestigationsPerDay}
	log.Info("复发没有重新自动调查", "incident", evt.IncidentID, "reason", reason, "lastAt", skip.LastAt, "runs24h", skip.Runs, "recurrence", evt.Recurrence)
	detail, err := json.Marshal(skip)
	if err != nil {
		log.Warn("复发没有重新调查的记录没写进时间线", "incident", evt.IncidentID, "err", err)
		return true
	}
	entry := &database.AIOpsIncidentTimeline{IncidentID: evt.IncidentID, Timestamp: now.UTC(), EventType: aiops.TimelineInvestigationSkipped, Detail: string(detail)}
	if err := e.incidentRepo.AddTimeline(ctx, entry); err != nil {
		log.Warn("复发没有重新调查的记录没写进时间线", "incident", evt.IncidentID, "err", err)
	}
	return true
}
