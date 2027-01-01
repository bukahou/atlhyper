// 复发时的自动调查节流：同一起事件自动调查过，复发后再升级不整套重跑（后台分析与它带出的深度分析都不跑）。
// 次数与上次的时刻、当时的严重度与成员数都从库里的报告算（重启不丢）；人点的重新调查不经这里
package investigation

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/store/database"
)

// autoRunWindow 「24 小时内最多自动调查几次」的窗口
const autoRunWindow = 24 * time.Hour

// autoRun 一次自动调查（库里一份开立 / 升级触发的报告）：什么时候、当时事件的严重度与成员数（旧报告为空串 / 0）
type autoRun struct {
	at       time.Time
	severity string
	members  int
}

// autoRunsOf 调查记录里的自动调查（新 → 旧）：认开立 / 升级 / 严重度升档触发的那几条——后台分析，或后台分析没做成时直接做的深度分析
// （两种角色都按这几个触发记；严重度升档的只有深度分析）；后台分析做完后带出的深度分析（auto_escalation）与它算同一次，不另算
func autoRunsOf(reports []*database.AIReport) []autoRun {
	var out []autoRun
	for _, r := range reports {
		if r.Trigger != aiops.TriggerIncidentCreated && r.Trigger != aiops.TriggerStateEscalated && r.Trigger != aiops.TriggerSeverityRaised {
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
	if e.sources.ReportRepo == nil {
		return false
	}
	reports, err := e.sources.ReportRepo.ListByIncident(ctx, evt.IncidentID)
	if err != nil {
		log.Warn("读这起事件的调查记录失败，复发照常自动调查", "incident", evt.IncidentID, "err", err)
		return false
	}
	entities, err := e.sources.IncidentRepo.GetEntities(ctx, evt.IncidentID)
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
	e.recordSkip(ctx, evt.IncidentID, now, skip)
	return true
}

// recordSkip 没有自动调查的那一条写进事件时间线（写不进只留日志：跳过本身照样生效）
func (e *Enricher) recordSkip(ctx context.Context, incidentID string, now time.Time, skip aiops.InvestigationSkip) {
	detail, err := json.Marshal(skip)
	if err != nil {
		log.Warn("没有自动调查的记录没写进时间线", "incident", incidentID, "err", err)
		return
	}
	entry := &database.AIOpsIncidentTimeline{IncidentID: incidentID, Timestamp: now.UTC(), EventType: aiops.TimelineInvestigationSkipped, Detail: string(detail)}
	if err := e.sources.IncidentRepo.AddTimeline(ctx, entry); err != nil {
		log.Warn("没有自动调查的记录没写进时间线", "incident", incidentID, "err", err)
	}
}

// subjectLookback 按对象数自动调查次数时，往回看多久开始的事件（次数只算 24 小时内的，事件可能开得更早）
const subjectLookback = 7 * 24 * time.Hour

// sameDetection 两起事件是不是同一个对象、同一条检测开的：同一主体，同一来源，同一条告警条件 / 同一项自带检测对同一个域名
func sameDetection(a, b *database.AIOpsIncident) bool {
	return a.ClusterID == b.ClusterID && a.Subject == b.Subject && a.Source == b.Source &&
		a.ConditionID == b.ConditionID && a.DetectorKey == b.DetectorKey && a.DetectorTarget == b.DetectorTarget
}

// skipSubjectCap 新开的一起要不要跳过自动调查：同一个对象、同一条检测（跨事件，含这一起）24 小时内已自动调查
// AutoInvestigationsPerDay 次就跳过，时间线记一条（按对象算的每天上限）。次数从库里的调查记录算；读不到时照常查（只留日志）
func (e *Enricher) skipSubjectCap(ctx context.Context, evt triggerEvent) bool {
	if e.sources.ReportRepo == nil {
		return false
	}
	inc, err := e.sources.IncidentRepo.GetByID(ctx, evt.IncidentID)
	if err != nil || inc == nil || inc.Subject == "" {
		if err != nil {
			log.Warn("读这起事件失败，照常自动调查", "incident", evt.IncidentID, "err", err)
		}
		return false
	}
	now := time.Now()
	siblings, err := e.sources.IncidentRepo.ListByEntity(ctx, inc.ClusterID, aiops.ServiceKeyAliases(inc.Subject), now.Add(-subjectLookback))
	if err != nil {
		log.Warn("读同一对象的事件失败，照常自动调查", "incident", evt.IncidentID, "err", err)
		return false
	}
	seen := map[string]bool{}
	var runs []autoRun
	for _, other := range append([]*database.AIOpsIncident{inc}, siblings...) {
		if other == nil || seen[other.ID] || !sameDetection(inc, other) {
			continue
		}
		seen[other.ID] = true
		reports, err := e.sources.ReportRepo.ListByIncident(ctx, other.ID)
		if err != nil {
			log.Warn("读同一对象的调查记录失败，照常自动调查", "incident", evt.IncidentID, "other", other.ID, "err", err)
			return false
		}
		runs = append(runs, autoRunsOf(reports)...)
	}
	n := recentRuns(now, runs)
	if n < model.AutoInvestigationsPerDay {
		return false
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].at.After(runs[j].at) })
	skip := aiops.InvestigationSkip{Reason: aiops.InvestigationSkipDailyCap, Scope: aiops.InvestigationScopeSubject, LastAt: runs[0].at.UTC(), Runs: n,
		AfterSeconds: model.AutoReinvestigateAfterSeconds, PerDay: model.AutoInvestigationsPerDay}
	log.Info("新开的事件没有自动调查：同一对象同一条检测 24 小时内次数够了", "incident", evt.IncidentID, "subject", inc.Subject, "runs24h", n, "lastAt", skip.LastAt)
	e.recordSkip(ctx, evt.IncidentID, now, skip)
	return true
}
