package core

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/stuckrollout"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 发布卡住的风险分：旧版本还在接请求时封在「中」；一个能接请求的都没有时到「高」
const (
	stuckRisk        = 0.55
	stuckRiskNoneUp  = 0.72
	stuckRiskPartial = 0.65
)

// overlayStuckRollouts 把卡住的发布接到工作负载的主体风险上。K8s 已经等满了期限：当场开、当场升级（告诉人），不再等保持期；
// 工作负载已经因为别的原因（拉不到镜像、反复崩）开着的，就是同一起里多一条证据
func (e *engine) overlayStuckRollouts(clusterID string, snap *cluster.ClusterSnapshot, subjectRisks map[string]*aiops.SubjectRisk, at time.Time) {
	stuck := stuckrollout.Find(snap, at)
	if len(stuck) > 0 && !e.detectorOn(model.DetectorRolloutStuck) {
		// 关着时只留已经升级的那几起（多半就是因它升级的，不能因为开关被拨就写成已恢复）；还没升级的不因它升级、不告诉人
		told := map[string]bool{}
		for _, entry := range e.sm.ActiveIncidents(clusterID) {
			told[entry.SubjectKey] = entry.CurrentState == aiops.StateIncident
		}
		stuck = slices.DeleteFunc(stuck, func(s aiops.StuckRollout) bool { return !told[s.SubjectKey] })
	}
	if !snap.FetchedAt.IsZero() {
		at = snap.FetchedAt
	}
	for i := range stuck {
		s := &stuck[i]
		risk := stuckRisk
		switch {
		case s.Available == 0:
			risk = stuckRiskNoneUp
		case !s.OldServing && s.Available < s.Desired:
			risk = stuckRiskPartial
		}
		raiseSubject(subjectRisks, s.SubjectKey, raised{risk: risk, confirmed: risk, since: s.Since, held: s.Held,
			signal: aiops.RiskSignal{Metric: aiops.MetricRolloutStuck, Score: risk, Detail: s.Words(at), Reason: s.Reason, Rollout: s}})
	}
}
