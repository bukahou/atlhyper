// background_skip.go 不自动调查的几种：超过间隔或每天次数的、测试工具引起的、由同组代表或源头那一起代为调查的。

package investigation

import (
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/shared/aiops"
	"context"
	"time"
)

// skipAuto 这次自动调查要不要跳过：复发后的升级按这一起事件的间隔与次数，新开的一起按同一对象同一条检测的每天上限
func (bt *backgroundTrigger) skipAuto(evt triggerEvent) bool {
	ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
	defer cancel()
	if evt.Recurrence > 0 {
		return bt.enricher.skipRecurrence(ctx, evt)
	}
	return bt.enricher.skipSubjectCap(ctx, evt)
}

// testToolSubject 主体在测试工具名单里的事件不自动调查（见 Enricher.testToolSubject）
func (bt *backgroundTrigger) testToolSubject(evt triggerEvent) bool {
	ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
	defer cancel()
	return bt.enricher.testToolSubject(ctx, evt.IncidentID)
}

// recordTestToolSkip 时间线记一条：主体在测试工具名单里，没有自动调查
func (bt *backgroundTrigger) recordTestToolSkip(evt triggerEvent) {
	ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
	defer cancel()
	bt.enricher.recordSkip(ctx, evt.IncidentID, time.Now(), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipTestTool})
}

// joinedElsewhere 这一起的调查该看别的那一起：组里不是代表的（grouped 为组编号，coGroupGate 给的）看代表，按依赖路径归到源头下的看源头。
// 时间线记一条（同一起、同一种只记一条）。触发时与深度分析真要带出时都用它：归并、归组在开立之后才算得出，先等的那一小段里可能已经变了。
// 已经开始的调查照查完
func (bt *backgroundTrigger) joinedElsewhere(evt triggerEvent, grouped string, now time.Time) bool {
	if grouped != "" {
		if bt.noteSkipOnce(evt.IncidentID, aiops.InvestigationSkipGrouped, now) {
			bt.enricher.skipGrouped(bt.lifetime(), evt.IncidentID, grouped)
		}
		return true
	}
	if root := bt.enricher.linkedRoot(evt.IncidentID); root != "" {
		if bt.noteSkipOnce(evt.IncidentID, aiops.InvestigationSkipLinked, now) {
			bt.enricher.skipLinked(bt.lifetime(), evt.IncidentID, root)
		}
		return true
	}
	return false
}

// linkedRoot 这一起现在归在哪个源头下（不接归并关系时为空串）
func (e *Enricher) linkedRoot(incidentID string) string {
	if e.sources.Links == nil {
		return ""
	}
	return e.sources.Links.LinkedRoot(incidentID)
}

// skipLinked 归到源头下的这一起不自动调查：时间线记一条（调查与复盘见源头）
func (e *Enricher) skipLinked(ctx context.Context, incidentID, rootID string) {
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	log.Info("这一起归到源头下，调查与复盘见源头，不另外自动调查", "incident", incidentID, "root", rootID)
	e.recordSkip(ctx, incidentID, time.Now(), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipLinked, RootIncidentID: rootID})
}

// skipTestTool 主体在测试工具名单命名空间里的事件：不自动调查，时间线记一条（reason = test_tool）。读不到事件时照常（只留日志）
func (e *Enricher) skipTestTool(ctx context.Context, incidentID string) bool {
	if !e.testToolSubject(ctx, incidentID) {
		return false
	}
	e.recordSkip(ctx, incidentID, time.Now(), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipTestTool})
	return true
}

// testToolSubject 主体在测试工具名单命名空间里的事件不自动调查（只判断，不记时间线）。读不到事件时照常（只留日志）
func (e *Enricher) testToolSubject(ctx context.Context, incidentID string) bool {
	if len(e.sources.TestTools.Namespaces) == 0 {
		return false
	}
	inc, err := e.sources.IncidentRepo.GetByID(ctx, incidentID)
	if err != nil || inc == nil {
		log.Warn("读事件失败，按名单判断要不要自动调查时照常", "incident", incidentID, "err", err)
		return false
	}
	ns := casefile.NamespaceOf(inc.Subject)
	if ns == "" {
		ns = casefile.NamespaceOf(inc.RootCause)
	}
	if !e.sources.TestTools.HasNamespace(ns) {
		return false
	}
	log.Info("主体在测试工具名单里，不自动调查", "incident", incidentID)
	return true
}
