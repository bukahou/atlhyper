package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// withFresh 主体风险带上「只按新证据算」的那一份
func withFresh(sr *aiops.SubjectRisk, fresh float64) *aiops.SubjectRisk {
	sr.Evidence = &aiops.SubjectEvidence{FreshRFinal: fresh}
	return sr
}

// 抬升只有旧读数撑着（全部读数 0.7、只按新证据 0）：不开立；计时不清零，新证据回来时从原来的起点接着算
func TestEvidence_RaiseNeedsFreshEvidence(t *testing.T) {
	f := newFixture(t)
	f.evaluate(selfRisk(svc, 0.7)) // 新证据：开始计时
	for range 6 {
		f.clock.Advance(10 * time.Second)
		f.evaluate(withFresh(selfRisk(svc, 0.7), 0))
	}
	f.clock.Advance(70 * time.Second) // 走到 2 分 10 秒，仍只有旧读数
	f.evaluate(withFresh(selfRisk(svc, 0.7), 0))
	f.wantKinds()
	if e := f.sm.GetEntry(testCluster, svc); e.ConditionMetSince != testEpoch.Unix() {
		t.Fatalf("旧读数的轮次不清零计时：起点 %d，应为 %d", e.ConditionMetSince, testEpoch.Unix())
	}
	f.clock.Advance(10 * time.Second)
	f.evaluate(selfRisk(svc, 0.7)) // 新证据回来：从原起点算已满 2 分钟
	f.wantKinds(aiops.TransitionCreated)
}

// 只按新证据算也够门槛时照常开立；严重度、峰值按新证据那一份
func TestEvidence_FreshEnoughOpensWithFreshSeverity(t *testing.T) {
	f := newFixture(t)
	f.hold(2*time.Minute, withFresh(selfRisk(svc, 0.9), 0.3))
	f.wantKinds(aiops.TransitionCreated)
	e := f.sm.GetEntry(testCluster, svc)
	if e.Severity != aiops.SeverityFromRisk(0.3) || e.PeakRisk != 0.3 {
		t.Fatalf("严重度 %s、峰值 %.2f，应按新证据 0.3：%s / 0.30", e.Severity, e.PeakRisk, aiops.SeverityFromRisk(0.3))
	}
}

// 已在警告：全部读数到了升级线、新证据没到（0.3）——不升级、不升档；回落按全部读数照常进入恢复观察
func TestEvidence_EscalationPausedClearingNot(t *testing.T) {
	f := newFixture(t)
	f.openWarning(svc, 0.3)
	f.hold(6*time.Minute, withFresh(selfRisk(svc, 0.9), 0.3))
	if f.state(svc) != aiops.StateWarning {
		t.Fatalf("新证据没到升级线，应停在警告：%s", f.state(svc))
	}
	if n := f.handler.count(aiops.TransitionSeverityRaised); n != 0 {
		t.Fatalf("旧读数不应升档：%d 次", n)
	}
	f.hold(5*time.Minute, withFresh(selfRisk(svc, 0.05), 0))
	if f.state(svc) != aiops.StateRecovery {
		t.Fatalf("回落按全部读数判，应进入恢复观察：%s", f.state(svc))
	}
}
