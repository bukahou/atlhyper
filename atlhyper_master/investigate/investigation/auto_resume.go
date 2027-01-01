// 重启后接着定重启前还没定下来的自动调查：等待（同一时刻开立的同类、代表等窗口结束）、排队与查到一半的只在内存里，
// 重启就没了。「定下来了」从库里推：有自动调查的报告，或时间线记过「没有自动调查」「自动调查没有完成」
package investigation

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// resumeLookback 接着定多久之内开立的：最长的等待是一个归组窗口（2 分钟），再留出重启本身要的时间
const resumeLookback = 15 * time.Minute

// resumeQueuedLookback 还在出问题的往回看得久一些：自动调查同时查的起数有上限，后面的可能排上很久还没轮到
const resumeQueuedLookback = time.Hour

// resumable 这起事件开立得够近、重启后还要接着定：now 之前 resumeLookback 之内的，或还在出问题、resumeQueuedLookback 之内的
func resumable(inc *database.AIOpsIncident, now time.Time) bool {
	if !inc.CreatedAt.Before(now.Add(-resumeLookback)) {
		return true
	}
	active := inc.State == string(aiops.StateWarning) || inc.State == string(aiops.StateIncident)
	return active && !inc.CreatedAt.Before(now.Add(-resumeQueuedLookback))
}

// ResumeAutoInvestigations 启动时接着定重启前没定下来的自动调查（须在引擎从库里放回组之后调用）。
// 只看检测与告警条件开的（会等归组的那几种）、开立得够近的事件（resumable）；已有自动调查的报告、
// 或时间线记过「没有自动调查」的不再动。组里不是代表的直接记一条 grouped（不调模型）；其余的交回队列，
// 照原来的规则定（代表等到窗口结束，已过了就马上查；之后的上限、预算照常）
func (e *Enricher) ResumeAutoInvestigations(ctx context.Context) {
	if e.bgTrigger == nil {
		return
	}
	e.restoreWithheldOnStart(ctx)
	now := time.Now()
	rows, err := e.sources.incidentRepo.ListForCoGroups(ctx, now.Add(-resumeQueuedLookback))
	if err != nil {
		log.Warn("读重启前开立的事件失败，重启前没定下来的自动调查不接着定", "err", err)
		return
	}
	resumed, grouped := 0, 0
	handled := map[string]bool{}
	defer func() { e.resumeDueAnalyses(ctx, rows, now, handled) }()
	for _, inc := range rows {
		if !holdsForCoGroup(inc) || !resumable(inc, now) || inc.IsExpected() {
			continue
		}
		decided, err := e.autoDecided(ctx, inc.ID)
		if err != nil {
			log.Warn("读这起事件的自动调查记录失败，不接着定", "incident", inc.ID, "err", err)
			continue
		}
		if decided {
			continue
		}
		handled[inc.ID] = true // 下面两种都由这里定了（交回队列的照原来的规则走，深度分析也照它排）
		if inc.CoGroupID != "" && inc.CoGroupID != inc.ID {
			e.skipGrouped(ctx, inc.ID, inc.CoGroupID)
			grouped++
			continue
		}
		if e.bgTrigger.Submit(triggerEvent{IncidentID: inc.ID, Severity: inc.Severity, Trigger: aiops.TriggerIncidentCreated, NewVersionDown: newVersionDown(inc), Recurrence: inc.Recurrence}) != nil {
			continue // 已停止或队列满（Submit 留痕）
		}
		resumed++
	}
	if resumed+grouped > 0 {
		log.Info("接着定重启前没定下来的自动调查", "resumed", resumed, "grouped", grouped)
	}
}

// holdsForCoGroup 这起事件的自动调查会不会先等归组：检测与告警条件开的才会（系统自己发现的不归组）
func holdsForCoGroup(inc *database.AIOpsIncident) bool {
	return inc.Source == database.IncidentSourceDetector || inc.Source == database.IncidentSourceCondition
}

// autoDecided 这起事件的自动调查定下来了没有：有自动调查的报告，或时间线记过「没有自动调查」或「自动调查没有完成」。
// 重启前被打断、没来得及记失败的不算已定（再试一次）
func (e *Enricher) autoDecided(ctx context.Context, incidentID string) (bool, error) {
	if e.sources.reportRepo != nil {
		reports, err := e.sources.reportRepo.ListByIncident(ctx, incidentID)
		if err != nil {
			return false, err
		}
		if len(autoRunsOf(reports)) > 0 {
			return true, nil
		}
	}
	timeline, err := e.sources.incidentRepo.GetTimeline(ctx, incidentID)
	if err != nil {
		return false, err
	}
	for _, row := range timeline {
		if decidesAuto(row) {
			return true, nil
		}
		// 自动调查没查完、已记下（重试会反复撞上限、反复花钱；人可以点重新调查）。人点的没查完不算自动调查已定
		if row.EventType == aiops.TimelineInvestigationFailed {
			if f, err := aiops.ParseInvestigationFailed(row.Detail); err == nil && f.Auto {
				return true, nil
			}
		}
	}
	return false, nil
}

// resumeDueAnalyses 重启前排着、还没到点的自动深度分析（analysis_hold.go）只在内存里：开立得够近（resumable）、还在进行、
// 不是组员、上面没有接着定的；这次自动调查有摘要却没有自动的深度分析，时间线也没记过「没有自动调查」「自动调查没有完成」的，
// 重新排到点（按开立时刻算，已过点的马上判；到点照常判断很快自己恢复）。宁可多判一次，不漏掉还在出问题的事件
func (e *Enricher) resumeDueAnalyses(ctx context.Context, rows []*database.AIOpsIncident, now time.Time, handled map[string]bool) {
	if e.bgTrigger == nil || e.sources.reportRepo == nil || e.sources.details == nil || e.bgTrigger.analysisHold <= 0 {
		return
	}
	n := 0
	for _, inc := range rows {
		if handled[inc.ID] || inc.IsExpected() || !resumable(inc, now) || (inc.CoGroupID != "" && inc.CoGroupID != inc.ID) {
			continue
		}
		if inc.State != string(aiops.StateWarning) && inc.State != string(aiops.StateIncident) {
			continue
		}
		pending, err := e.dueAnalysisLost(ctx, inc.ID)
		if err != nil {
			log.Warn("读这起事件的自动调查记录失败，排着的深度分析不接着定", "incident", inc.ID, "err", err)
			continue
		}
		if !pending {
			continue
		}
		evt := triggerEvent{IncidentID: inc.ID, Severity: inc.Severity, Trigger: aiops.TriggerIncidentCreated, NewVersionDown: newVersionDown(inc), Recurrence: inc.Recurrence, At: inc.CreatedAt}
		evt.due = &dueAnalysis{req: AnalysisRequest{IncidentID: inc.ID, Trigger: aiops.TriggerAutoEscalation}, opened: inc.CreatedAt}
		wait := inc.CreatedAt.Add(e.bgTrigger.analysisHold).Sub(e.bgTrigger.clockNow())
		if !e.bgTrigger.addPendingDue(inc.ID) {
			continue
		}
		if wait > 0 {
			e.bgTrigger.scheduleDueAnalysis(wait, evt)
		} else if e.bgTrigger.Submit(evt) != nil {
			e.bgTrigger.clearPendingDue(inc.ID)
			continue
		}
		n++
	}
	if n > 0 {
		log.Info("接着定重启前排着的自动深度分析", "count", n)
	}
}

// dueAnalysisLost 这起事件的自动调查有摘要、却没有自动的深度分析（报告或没查完的记录），时间线也没记过「没有自动调查」：
// 重启前排着的深度分析多半跟着重启没了
func (e *Enricher) dueAnalysisLost(ctx context.Context, incidentID string) (bool, error) {
	reports, err := e.sources.reportRepo.ListByIncident(ctx, incidentID)
	if err != nil {
		return false, err
	}
	summarized := false
	for _, r := range reports {
		auto := r.Trigger == aiops.TriggerIncidentCreated || r.Trigger == aiops.TriggerStateEscalated || r.Trigger == aiops.TriggerAutoEscalation || r.Trigger == aiops.TriggerSeverityRaised
		switch {
		case r.Role == ai.RoleAnalysis && auto:
			return false, nil
		case r.Role == ai.RoleBackground && (r.Trigger == aiops.TriggerIncidentCreated || r.Trigger == aiops.TriggerStateEscalated):
			summarized = true
		}
	}
	if !summarized {
		return false, nil
	}
	timeline, err := e.sources.incidentRepo.GetTimeline(ctx, incidentID)
	if err != nil {
		return false, err
	}
	for _, row := range timeline {
		if decidesAuto(row) {
			return false, nil
		}
		if row.EventType == aiops.TimelineInvestigationFailed {
			if f, err := aiops.ParseInvestigationFailed(row.Detail); err == nil && f.Auto && f.Role == aiops.InvestigationRoleAnalysis {
				return false, nil
			}
		}
	}
	return true, nil
}
