// atlhyper_master_v2/aiops/enricher/analysis_hold.go
// 自动深度分析先等一小段（model.AutoAnalysisHoldSeconds，从开立算）：到点照深度分析自己的规则判断，规则都过了、就要带出时，
// 风险已回落、累计异常够得上「很快自己恢复」（incident.QuickSelfRecovered，与复盘同一个口径）的不带出，时间线记一条；
// 没回落的照常做。等的期间归进一组（不是代表）或归到源头下的也不带出（backgroundTrigger.joinedElsewhere，与触发时同一个判断）。摘要不等；人点的深度分析、补充说明重新调查、提问都不经这里
package investigation

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
)

// IncidentDetailReader 事件详情，与事件页同一份（进行中、风险已回落在确认的带 Clearing，累计异常只算到回落）；aiops.Engine 满足
type IncidentDetailReader interface {
	GetIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error)
}

// SetIncidentDetails 接上事件详情：自动深度分析到点时据此判断很快自己恢复（不接时不等，开立后马上判断）
func (e *Enricher) SetIncidentDetails(r IncidentDetailReader) { e.details = r }

// autoAnalysisHold 生产上自动深度分析从开立起先等多久（newBackgroundTrigger 用；测试里按字面拼的触发器为 0 = 不等）
const autoAnalysisHold = time.Duration(model.AutoAnalysisHoldSeconds) * time.Second

// dueAnalysis 排到点再判的那次自动深度分析
type dueAnalysis struct {
	req AnalysisRequest
	// markRan 带出时占这种触发的去重窗口（摘要没排上、这次自动调查只有深度分析时；摘要排上了的已在当时占过）
	markRan bool
	// opened 这起事件开立的时刻：这之后人点过的深度分析算已经做了，到点不再自动做
	opened time.Time
}

// autoAnalysis 自动调查里的深度分析：开立后还没到等的时长就排到点再判（返回 false，到点带出时再占去重窗口）；
// 已到点就马上判（含很快自己恢复的判断）。不等（没配等多久、没接事件详情）时照原来马上判
func (bt *backgroundTrigger) autoAnalysis(evt triggerEvent, req AnalysisRequest, markRan bool) bool {
	if bt.analysisHold <= 0 || bt.enricher.details == nil {
		return bt.maybeTriggerAnalysisReq(evt, req)
	}
	opened := bt.analysisOpenedAt(evt)
	if wait := opened.Add(bt.analysisHold).Sub(bt.clockNow()); !opened.IsZero() && wait > 0 {
		if bt.addPendingDue(evt.IncidentID) {
			log.Info("自动深度分析先等：开立后看会不会很快自己恢复", "incident", evt.IncidentID, "wait", wait.Round(time.Second).String())
			due := evt
			due.due = &dueAnalysis{req: req, markRan: markRan, opened: opened}
			bt.scheduleDueAnalysis(wait, due)
		}
		return false
	}
	return bt.analysisAtDue(evt, req)
}

// analysisOpenedAt 等的时长从几点算：这起事件开立的时刻。读不到事件时按这次变化的时刻，也没有为零（不等，马上判）
func (bt *backgroundTrigger) analysisOpenedAt(evt triggerEvent) time.Time {
	ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
	defer cancel()
	row, err := bt.enricher.incidentRepo.GetByID(ctx, evt.IncidentID)
	if err != nil || row == nil {
		log.Warn("读事件的开立时刻失败，按这次变化的时刻算等到几点", "incident", evt.IncidentID, "err", err)
		return evt.At
	}
	return row.CreatedAt
}

// scheduleDueAnalysis 到点把这次深度分析交回队列；队列满了或已停止（Submit 留痕）时放掉，之后的触发可以再排
func (bt *backgroundTrigger) scheduleDueAnalysis(wait time.Duration, evt triggerEvent) {
	if bt.scheduleDue != nil {
		bt.scheduleDue(wait, evt)
		return
	}
	time.AfterFunc(wait, func() {
		if bt.Submit(evt) != nil {
			bt.clearPendingDue(evt.IncidentID)
		}
	})
}

// runDueAnalysis 到点的那次深度分析（工作协程里）
func (bt *backgroundTrigger) runDueAnalysis(evt triggerEvent) {
	bt.clearPendingDue(evt.IncidentID)
	due := evt.due
	evt.due = nil
	if job, ok := bt.enricher.AnalysisStatus(evt.IncidentID); ok && job.RequestedBy != "" && !job.StartedAt.Before(due.opened) {
		log.Info("等的期间人点过深度分析，到点不再自动做", "incident", evt.IncidentID, logger.KeyActor, job.RequestedBy)
		return
	}
	if bt.analysisAtDue(evt, due.req) && due.markRan {
		bt.markRan(evt, bt.clockNow())
	}
}

// analysisAtDue 到点判断：读一次事件详情（严重度取现在的峰值），带给深度分析的规则做最后一项判断
func (bt *backgroundTrigger) analysisAtDue(evt triggerEvent, req AnalysisRequest) bool {
	ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
	defer cancel()
	return bt.maybeTriggerAnalysisReq(bt.withDetail(ctx, evt, req))
}

// withDetail 带上事件现在的详情，严重度取现在的峰值；读不到时照原样、不看是否很快自己恢复
func (bt *backgroundTrigger) withDetail(ctx context.Context, evt triggerEvent, req AnalysisRequest) (triggerEvent, AnalysisRequest) {
	d, err := bt.enricher.details.GetIncidentDetail(ctx, evt.IncidentID)
	if err != nil || d == nil {
		log.Warn("读不到事件详情，自动深度分析照常判断（不看是否很快自己恢复）", "incident", evt.IncidentID, "err", err)
	} else if d.Severity != "" {
		evt.Severity = d.Severity
	}
	req.heldDetail = d
	return evt, req
}

// quickRecoveredAtDue 到点时这起事件风险已回落（还在进行、在确认中），且够得上很快自己恢复：不带出深度分析，时间线记一条。
// 进了恢复观察的不算（开立后这么短就进恢复观察的是对象被删这一类，复盘的口径也不算它）
func (bt *backgroundTrigger) quickRecoveredAtDue(evt triggerEvent, d *aiops.IncidentDetail) bool {
	if d == nil || d.Clearing == nil || !incident.QuickSelfRecovered(d, false) {
		return false
	}
	log.Info("很快自己恢复了，不自动做深度分析", "incident", evt.IncidentID, "activeSeconds", d.ActiveSeconds)
	now := bt.clockNow()
	if bt.noteSkipOnce(evt.IncidentID, aiops.InvestigationSkipQuickRecovery, now) {
		ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
		defer cancel()
		bt.enricher.recordSkip(ctx, evt.IncidentID, now, aiops.InvestigationSkip{Reason: aiops.InvestigationSkipQuickRecovery,
			WaitSeconds: int(bt.analysisHold / time.Second), LimitSeconds: model.PostmortemQuickRecoverySeconds, ActiveSeconds: d.ActiveSeconds})
	}
	return true
}

// addPendingDue 这起事件还没有排着的到点深度分析：记下并返回 true；已有时返回 false（排着的那次到点按那时的情况判，不再另排）
func (bt *backgroundTrigger) addPendingDue(incidentID string) bool {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	if bt.pendingDue[incidentID] {
		return false
	}
	if bt.pendingDue == nil {
		bt.pendingDue = map[string]bool{}
	}
	bt.pendingDue[incidentID] = true
	return true
}

func (bt *backgroundTrigger) clearPendingDue(incidentID string) {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	delete(bt.pendingDue, incidentID)
}
