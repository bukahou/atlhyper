// evaluate.go 一轮的后半段：实体风险按主体聚合，挂上各种另外判出来的，交给状态机，再算归组、被连带的、K8s 事件
package core

import (
	"AtlHyper/atlhyper_master/detect/aiops/nodedown"
	"AtlHyper/atlhyper_master/detect/aiops/sustained"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/subject"
	"AtlHyper/model_v3/cluster"
)

// evaluateSubjects 把实体风险按主体聚合后交给状态机。
// 风险计算、基线、依赖图仍以实体为单位；只有状态机与事件以主体为单位。
// ev 是这一轮各路的采集情况与只按新证据算的实体风险（nil = 全部是新的），挂在各主体上交给状态机
func (e *engine) evaluateSubjects(
	clusterID string,
	snap *cluster.ClusterSnapshot,
	entityRisks map[string]*aiops.EntityRisk,
	ev *roundEvidence,
	downs []nodedown.Episode,
	worse ...sustained.Finding,
) {
	subjects := subject.ResolveSubjects(snap)
	relearning := e.legacyServices.alias(clusterID, entityRisks, subjects, e.sm, e.stateManager, e.clockNow())
	subjectRisks := subject.AggregateBySubject(entityRisks, subjects)
	ev.attach(subjectRisks, subjects)
	attachServing(subjectRisks, snap)
	e.blinks.hold(clusterID, subjectRisks, e.clockNow())
	markRelearning(subjectRisks, relearning)
	overlayNodeDowns(subjectRisks, snap, downs)
	e.overlayNoPods(clusterID, snap, subjects, subjectRisks, e.clockNow())
	e.markAllDown(clusterID, snap, subjectRisks, downs, e.clockNow())
	overlayPlatformFaults(subjectRisks, e.observePlatform(clusterID, snap, downs, e.clockNow()))
	overlaySustained(subjectRisks, subjects, worse)
	attachObjectSpans(snap, subjectRisks, e.clockNow())
	e.attachRealSpans(clusterID, subjectRisks, subjects, ev, worse)
	e.overlayStuckRollouts(clusterID, snap, subjectRisks, e.clockNow())
	e.overlayMemoryFilling(clusterID, snap, subjects, subjectRisks, e.clockNow())
	e.nodeReadings.hold(clusterID, snap, subjectRisks, e.clockNow())
	e.markRequestsWorse(clusterID, subjectRisks)
	e.sm.EvaluateWithAbsence(e.bgCtx, clusterID, subjectRisks, ev.absenceCheck())
	e.reviewExpectedDetected(clusterID, subjectRisks)
	now := e.clockNow()
	e.recordActiveSignals(clusterID, subjectRisks, now)
	e.newUsuals.noteSignals(clusterID, subjectRisks)
	if e.corr != nil {
		e.tenants.observe(clusterID, e.corr.GetGraph(clusterID), subjects, downs)
	}
	e.ended.observe(clusterID, snap, subjects, now)
	round := e.updateLinks(clusterID, subjects, now)
	e.updateBlames(e.bgCtx, clusterID, snap, subjects, now)
	e.updateOneCause(e.bgCtx, clusterID, snap, subjects, now)
	e.updateImpacts(clusterID, snap, round, now)
	e.recordK8sEvents(clusterID, snap, round, now)
}
