package incident

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 条件与自带检测开的事件：风险是按严重度换算的常数，不是测出来的。事件标出风险的来历，时间线不带这个常数
func TestGetIncident_RiskBasis(t *testing.T) {
	s, _ := openSQLiteStore(t)
	ctx := t.Context()
	risk := workloadRisk(crashingPod(podA, 0.7))
	cond := func(tr *aiops.IncidentTransition) {
		tr.Condition = &aiops.ConditionTrigger{ID: "cond-1", Name: "示例", Metric: "service.error_rate", Threshold: 5, Unit: "percent", Value: 9}
	}
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, risk, cond), risk)
	s.ApplyTransition(ctx, change(aiops.TransitionEscalated, transitionEpoch, risk, cond), risk)

	d := loadDetail(t, s)
	if d.RiskBasis != aiops.RiskBasisSeverity {
		t.Fatalf("条件开的事件：风险按严重度换算：%q", d.RiskBasis)
	}
	for _, it := range d.TimelineView {
		if it.Risk != nil {
			t.Errorf("时间线不带按严重度换算的风险：%+v", it)
		}
	}

	s2, _ := openSQLiteStore(t)
	s2.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, risk), risk)
	s2.ApplyTransition(ctx, change(aiops.TransitionEscalated, transitionEpoch, risk), risk)
	d2 := loadDetail(t, s2)
	withRisk := false
	for _, it := range d2.TimelineView {
		withRisk = withRisk || it.Risk != nil
	}
	if d2.RiskBasis != aiops.RiskBasisEngine || !withRisk {
		t.Errorf("系统发现的事件：引擎打分、时间线照常带风险：%q %v", d2.RiskBasis, withRisk)
	}
}
