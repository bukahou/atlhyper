// background_analysis.go 自动深度调查：能不能开始、不能时记下原因，排到的时候再核对一次。

package investigation

import (
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/shared/aiops"
	"context"
	"time"
)

// maybeTriggerAnalysisAs 看要不要自动深度分析，记成 trigger 这种自动触发（模式、定时窗口、严重度、额度与备用提供商的规则相同）；返回带没带出
func (bt *backgroundTrigger) maybeTriggerAnalysisAs(evt triggerEvent, trigger string) bool {
	return bt.maybeTriggerAnalysisReq(evt, AnalysisRequest{IncidentID: evt.IncidentID, Trigger: trigger})
}

// maybeTriggerAnalysisReq 同上，带出时发 req；名额满了排队的，轮到时照同一套规则再判一次（recheckQueued）
func (bt *backgroundTrigger) maybeTriggerAnalysisReq(evt triggerEvent, req AnalysisRequest) bool {
	if bt.analysisRefused(evt, req) != "" {
		return false
	}
	req.auto = &autoOrigin{bt: bt, evt: evt}
	log.Info("触发 analysis 深度分析", "incident", evt.IncidentID, "severity", evt.Severity)
	// 通过 Enricher.TriggerAnalysis 异步执行深度分析
	return bt.enricher.TriggerAnalysis(req)
}

// refusalNoted 不自动做深度分析，原因由那条规则自己记进了时间线（额度用完、归到别处、很快自己恢复、沿用上一份结论）
const refusalNoted = "noted"

// analysisRefused 自动深度分析现在该不该做：空串 = 该做；否则为什么不做——refusalNoted，或轮到排队的那次时要记的原因（InvestigationSkipQueue*，
// 触发那一刻不记：配置本来就不让查）。触发时与排队轮到时都走这里
func (bt *backgroundTrigger) analysisRefused(evt triggerEvent, req AnalysisRequest) string {
	if bt.budgets == nil {
		return aiops.InvestigationSkipQueueNotDue
	}
	if !bt.enricher.autoModelAllowed(bt.lifetime(), evt.IncidentID) {
		return aiops.InvestigationSkipQueueAutoOff
	}

	// 读取 analysis 角色的自动触发阈值（同时完成跨日 / 跨月清零）
	current, err := bt.budgets.Current(bt.lifetime(), "analysis")
	if err != nil {
		log.Warn("读取深度分析预算失败，本次不自动触发", "incident", evt.IncidentID, "err", err)
		return aiops.InvestigationSkipQueueNotDue
	}
	if current == nil {
		return aiops.InvestigationSkipQueueNotDue
	}

	// 触发模式判断
	switch current.AutoTriggerMode {
	case "manual":
		log.Info("深度分析设为手动模式，跳过自动触发", "incident", evt.IncidentID)
		return aiops.InvestigationSkipQueueNotDue
	case "schedule":
		if !isWithinSchedule(current.ScheduleStartTime, current.ScheduleEndTime, time.Now().In(bt.location)) {
			log.Info("深度分析不在定时窗口内，跳过",
				"incident", evt.IncidentID,
				"window", current.ScheduleStartTime+"~"+current.ScheduleEndTime)
			return aiops.InvestigationSkipQueueNotDue
		}
	}

	minSeverity := current.AutoTriggerMinSeverity
	if minSeverity == "" || minSeverity == "off" || !evt.reaches(minSeverity) {
		return aiops.InvestigationSkipQueueNotDue
	}

	// 能不能调（额度、备用提供商）：与人点的调查同一处判断
	if !bt.enricher.autoCallable(bt.lifetime(), evt.IncidentID, ai.RoleAnalysis) {
		return refusalNoted
	}

	// 触发之后（先等的那一小段里、排队时）才归进一组或归到源头下的：与触发时同一个判断
	_, grouped := bt.enricher.coGroupGate(evt)
	if bt.joinedElsewhere(evt, grouped, bt.clockNow()) {
		return refusalNoted
	}

	// 先等了一小段的：到点时风险已回落、很快自己恢复的不带出（analysis_hold.go）
	if bt.quickRecoveredAtDue(evt, req.heldDetail) {
		return refusalNoted
	}

	// 上一份结论还新、之后没有新的证据：沿用它，不再做一遍（fresh_conclusion_gate.go）
	if bt.reuseConclusion(evt, req.Trigger) {
		return refusalNoted
	}
	return ""
}

// recheckQueued 排队的自动深度分析轮到了：事件没关闭、照触发时的规则现在仍该做才开始（排队可能等上十几分钟，这期间档位、触发方式、
// 额度与事件都可能变了）。不开始的在时间线写明原因。读不到事件时不挡（照触发时的规则判）
func (bt *backgroundTrigger) recheckQueued(evt triggerEvent, req AnalysisRequest) bool {
	ctx, cancel := context.WithTimeout(bt.lifetime(), recordTimeout)
	defer cancel()
	refused := ""
	if inc, err := bt.enricher.sources.incidentRepo.GetByID(ctx, evt.IncidentID); err != nil {
		log.Warn("排队的自动调查轮到时没读到事件，照别的规则判", "incident", evt.IncidentID, "err", err)
	} else if inc != nil && inc.ResolvedAt != nil {
		refused = aiops.InvestigationSkipQueueClosed
	}
	if refused == "" {
		if req.heldDetail != nil { // 先等过一小段的：事件详情是那时读的，重读一次再看是不是很快自己恢复
			evt, req = bt.withDetail(ctx, evt, req)
		}
		refused = bt.analysisRefused(evt, req)
	}
	if refused == "" {
		return true
	}
	log.Info("排队的自动调查轮到时已不该查，没有开始", "incident", evt.IncidentID, "reason", refused)
	if refused != refusalNoted {
		bt.enricher.recordSkip(ctx, evt.IncidentID, time.Now(), aiops.InvestigationSkip{Reason: refused})
	}
	return false
}
