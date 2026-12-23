package source

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
)

// 升级那一句：比平时差的写出现在、平时与多久，别的照旧写峰值风险
func TestEscalatedSummary(t *testing.T) {
	said := func(transition aiops.IncidentTransition) string {
		transition.Kind, transition.ToState = aiops.TransitionEscalated, aiops.StateIncident
		a, _ := IncidentAlert(transition, &database.NotifyPolicy{IncidentAlertsEnabled: true})
		return a.Summary
	}
	at := time.Date(2026, 12, 20, 2, 30, 0, 0, time.UTC)
	now, sameTime, earlier := 480.0, 240.0, 230.0
	transition := aiops.IncidentTransition{At: at, PeakRisk: 0.75, Problem: &aiops.IncidentProblem{Signal: aiops.SignalAPMLatency, Reason: aiops.ReasonAboveUsual,
		Usual: &aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: &now, SameTime: &sameTime, Days: 7, Earlier: &earlier, Since: at.Add(-25 * time.Minute)}}}
	want := "链路延迟升高（比平时高很多，一直没降），P95 480 毫秒，平时：前 7 天这个时候最高 240 毫秒，变差之前的几小时 230 毫秒；已经 25 分钟，还没好"
	if got := said(transition); got != want {
		t.Errorf("写成：%s", got)
	}
	transition.Problem = &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "OOMKilled"}
	if got := said(transition); got != "容器异常（内存超限被终止），风险持续偏高，已升级为事件（峰值风险 75）" {
		t.Errorf("别的问题：%s", got)
	}
}
