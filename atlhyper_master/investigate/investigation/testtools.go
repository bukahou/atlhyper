package investigation

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/testtools"
)

// 测试工具名单在调查上下文上的规则：上下文里名单命名空间的对象一律去掉（成员、时间线里写成员的条目、K8s 事件、同时段事件、同一组的事件、快照）；
// 快照里对象上键命中注解前缀的注解去掉（对象本身照留）。
// 这一起事件自己的主体所在的命名空间除外（只有人手动调查主体在名单里的事件时才会碰到）。工具结果另由工具底座按同一份名单去掉。

// contextHidden 这一起事件的上下文要藏的名单：去掉主体自己的命名空间（注解前缀照留：主体自己身上测试工具写的注解同样去掉）
func (e *Enricher) contextHidden(inc *database.AIOpsIncident) testtools.List {
	if e.testTools.IsEmpty() {
		return e.testTools
	}
	own := namespaceOf(inc.Subject)
	if own == "" {
		own = namespaceOf(inc.RootCause)
	}
	l := testtools.List{EventAPIPrefixes: e.testTools.EventAPIPrefixes, AnnotationPrefixes: e.testTools.AnnotationPrefixes}
	for _, ns := range e.testTools.Namespaces {
		if ns != own {
			l.Namespaces = append(l.Namespaces, ns)
		}
	}
	return l
}

// hideEntities 去掉名单命名空间里的成员
func hideEntities(l testtools.List, entities []*database.AIOpsIncidentEntity) []*database.AIOpsIncidentEntity {
	if len(l.Namespaces) == 0 {
		return entities
	}
	out := make([]*database.AIOpsIncidentEntity, 0, len(entities))
	for _, en := range entities {
		if !l.HasNamespace(namespaceOf(en.EntityKey)) {
			out = append(out, en)
		}
	}
	return out
}

// hideIncidents 去掉主体在名单命名空间里的事件（同时段、同一组、历史）
func hideIncidents(l testtools.List, list []*database.AIOpsIncident) []*database.AIOpsIncident {
	if len(l.Namespaces) == 0 {
		return list
	}
	out := make([]*database.AIOpsIncident, 0, len(list))
	for _, inc := range list {
		ns := namespaceOf(inc.Subject)
		if ns == "" {
			ns = namespaceOf(inc.RootCause)
		}
		if !l.HasNamespace(ns) {
			out = append(out, inc)
		}
	}
	return out
}

// hideEvents 去掉关联对象在名单命名空间里的持久化 K8s 事件
func hideEvents(l testtools.List, rows []*database.ClusterEvent) []*database.ClusterEvent {
	if len(l.Namespaces) == 0 {
		return rows
	}
	out := make([]*database.ClusterEvent, 0, len(rows))
	for _, r := range rows {
		if !l.HasNamespace(r.InvolvedNamespace) {
			out = append(out, r)
		}
	}
	return out
}

// hideTimeline 去掉写的是名单命名空间里成员的时间线条目（事件自己的状态变化记在主体 / 根因上，不受影响）
func hideTimeline(l testtools.List, rows []*database.AIOpsIncidentTimeline) []*database.AIOpsIncidentTimeline {
	if len(l.Namespaces) == 0 {
		return rows
	}
	out := make([]*database.AIOpsIncidentTimeline, 0, len(rows))
	for _, r := range rows {
		if !l.HasNamespace(namespaceOf(r.EntityKey)) {
			out = append(out, r)
		}
	}
	return out
}

// hideTestTools 证据里去掉名单命名空间的对象（快照按工具结果的同一条规则，toolkit.HideTestToolsIn）
func (ev *incidentEvidence) hideTestTools(l testtools.List) {
	if l.IsEmpty() {
		return
	}
	ev.entities = hideEntities(l, ev.entities)
	ev.timeline = hideTimeline(l, ev.timeline)
	ev.historical = hideIncidents(l, ev.historical)
	ev.events = hideEvents(l, ev.events)
	ev.recordedEvents = slices.DeleteFunc(ev.recordedEvents, func(r *database.AIOpsIncidentK8sEvent) bool { return l.HasNamespace(r.Namespace) })
	ev.concurrent = hideIncidents(l, ev.concurrent)
	ev.coGroup = hideIncidents(l, ev.coGroup)
	ev.links.hide(l)
	ev.snapshot, _ = toolkit.HideTestToolsIn(ev.snapshot, l)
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
	if len(e.testTools.Namespaces) == 0 {
		return false
	}
	inc, err := e.incidentRepo.GetByID(ctx, incidentID)
	if err != nil || inc == nil {
		log.Warn("读事件失败，按名单判断要不要自动调查时照常", "incident", incidentID, "err", err)
		return false
	}
	ns := namespaceOf(inc.Subject)
	if ns == "" {
		ns = namespaceOf(inc.RootCause)
	}
	if !e.testTools.HasNamespace(ns) {
		return false
	}
	log.Info("主体在测试工具名单里，不自动调查", "incident", incidentID)
	return true
}
