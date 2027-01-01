package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

const confirmedNode = "_cluster/node/n1"

// confirmedRisk 主体风险里有一份已经连续确认过的（高 own，从 ago 之前开始）
func confirmedRisk(total, own float64, since time.Time) *aiops.SubjectRisk {
	sr := selfRisk(confirmedNode, total)
	sr.Confirmed = &aiops.ConfirmedRisk{RFinal: own, Since: since}
	return sr
}

// 已经连续确认过的：第一次见到就开立（不再等两分钟），下一轮升级；开始时间是检查第一次不正常的时刻
func TestConfirmed_OpensAndEscalatesWithoutHold(t *testing.T) {
	f := newFixture(t)
	since := f.clock.Now().Add(-65 * time.Second)
	f.evaluate(confirmedRisk(0.7, 0.7, since))
	f.wantKinds(aiops.TransitionCreated)
	if e := f.sm.GetEntry(testCluster, confirmedNode); e.EpisodeStartedAt != since.Unix() {
		t.Errorf("开始时间 %d，应为 %d", e.EpisodeStartedAt, since.Unix())
	}
	f.clock.Advance(10 * time.Second)
	f.evaluate(confirmedRisk(0.7, 0.7, since))
	f.wantKinds(aiops.TransitionCreated, aiops.TransitionEscalated)
}

// 风险是别的信号抬过线的、确认过的那一份自己不到线：照常等
func TestConfirmed_OtherSignalsStillWait(t *testing.T) {
	f := newFixture(t)
	since := f.clock.Now().Add(-time.Hour)
	f.evaluate(confirmedRisk(0.7, 0.1, since))
	f.clock.Advance(time.Minute)
	f.evaluate(confirmedRisk(0.7, 0.1, since))
	f.wantKinds()
	// 开立了、自己只到「中」：不跟着马上升级
	g := newFixture(t)
	g.evaluate(confirmedRisk(0.7, 0.5, since))
	g.clock.Advance(10 * time.Second)
	g.evaluate(confirmedRisk(0.7, 0.5, since))
	g.wantKinds(aiops.TransitionCreated)
}

// 恢复照旧要等满：好了一轮不算好
func TestConfirmed_RecoveryStillHolds(t *testing.T) {
	f := newFixture(t)
	since := f.clock.Now().Add(-65 * time.Second)
	f.evaluate(confirmedRisk(0.7, 0.7, since))
	f.clock.Advance(10 * time.Second)
	f.evaluate(selfRisk(confirmedNode, 0))
	f.wantKinds(aiops.TransitionCreated)
	f.hold(5*time.Minute, selfRisk(confirmedNode, 0))
	f.wantKinds(aiops.TransitionCreated, aiops.TransitionRecoveryStarted)
}
