package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 四个门槛都是严格比较（风险正好等于门槛不算越过），持续时长是「满了就算」（正好持续到 hold 那一轮生效）。
// 风险用门槛本身与它旁边 0.01 的两个值；正好等于门槛的那一组持续得比 hold 长得多，比较改成含等号时这里会红

const boundaryKey = "shop/service/gateway"

// 开立：正好 0.2 持续多久都不开；0.21 持续 2 分钟差 1 秒不开，满 2 分钟开
func TestThresholdBoundary_Open(t *testing.T) {
	f := newFixture(t)
	f.hold(4*raisedHold, selfRisk(boundaryKey, riskRaised))
	if n := f.handler.count(aiops.TransitionCreated); n != 0 {
		t.Fatalf("风险正好 %v：开了 %d 起，want 0", riskRaised, n)
	}
	f.hold(raisedHold-time.Second, selfRisk(boundaryKey, riskRaised+0.01))
	if n := f.handler.count(aiops.TransitionCreated); n != 0 {
		t.Fatalf("越过门槛差 1 秒满 %s：开了 %d 起，want 0", raisedHold, n)
	}
	f.clock.Advance(time.Second)
	f.evaluate(selfRisk(boundaryKey, riskRaised+0.01))
	if n := f.handler.count(aiops.TransitionCreated); n != 1 {
		t.Fatalf("越过门槛满 %s：开了 %d 起，want 1", raisedHold, n)
	}
}

// warningOf 一起刚开的警告（风险 0.3）
func warningOf(t *testing.T) *fixture {
	f := newFixture(t)
	f.hold(raisedHold, selfRisk(boundaryKey, 0.3))
	if f.handler.count(aiops.TransitionCreated) != 1 {
		t.Fatal("前提：已开成警告")
	}
	return f
}

// 升级：警告里正好 0.5 持续多久都不升级；0.51 满 5 分钟升级
func TestThresholdBoundary_Escalate(t *testing.T) {
	f := warningOf(t)
	f.hold(4*escalatedHold, selfRisk(boundaryKey, riskEscalated))
	if n := f.handler.count(aiops.TransitionEscalated); n != 0 {
		t.Fatalf("风险正好 %v：升级 %d 次，want 0", riskEscalated, n)
	}
	f.hold(escalatedHold-time.Second, selfRisk(boundaryKey, riskEscalated+0.01))
	if n := f.handler.count(aiops.TransitionEscalated); n != 0 {
		t.Fatalf("越过门槛差 1 秒满 %s：升级 %d 次，want 0", escalatedHold, n)
	}
	f.clock.Advance(time.Second)
	f.evaluate(selfRisk(boundaryKey, riskEscalated+0.01))
	if n := f.handler.count(aiops.TransitionEscalated); n != 1 {
		t.Fatalf("越过门槛满 %s：升级 %d 次，want 1", escalatedHold, n)
	}
}

// 警告恢复：正好 0.15 持续多久都不进恢复观察；0.14 满 5 分钟进
func TestThresholdBoundary_WarningCleared(t *testing.T) {
	f := warningOf(t)
	f.hold(4*warningClearedHold, selfRisk(boundaryKey, riskCleared))
	if n := f.handler.count(aiops.TransitionRecoveryStarted); n != 0 {
		t.Fatalf("风险正好 %v：进恢复观察 %d 次，want 0", riskCleared, n)
	}
	f.hold(warningClearedHold-time.Second, selfRisk(boundaryKey, riskCleared-0.01))
	if n := f.handler.count(aiops.TransitionRecoveryStarted); n != 0 {
		t.Fatalf("低于门槛差 1 秒满 %s：进恢复观察 %d 次，want 0", warningClearedHold, n)
	}
	f.clock.Advance(time.Second)
	f.evaluate(selfRisk(boundaryKey, riskCleared-0.01))
	if n := f.handler.count(aiops.TransitionRecoveryStarted); n != 1 {
		t.Fatalf("低于门槛满 %s：进恢复观察 %d 次，want 1", warningClearedHold, n)
	}
}

// 事件恢复：事件中正好 0.15 持续多久都不进恢复观察；0.14 满 10 分钟进
func TestThresholdBoundary_IncidentCleared(t *testing.T) {
	f := warningOf(t)
	f.hold(escalatedHold, selfRisk(boundaryKey, 0.6))
	if f.handler.count(aiops.TransitionEscalated) != 1 {
		t.Fatal("前提：已升级成事件中")
	}
	f.hold(4*incidentClearedHold, selfRisk(boundaryKey, riskCleared))
	if n := f.handler.count(aiops.TransitionRecoveryStarted); n != 0 {
		t.Fatalf("风险正好 %v：进恢复观察 %d 次，want 0", riskCleared, n)
	}
	f.hold(incidentClearedHold-time.Second, selfRisk(boundaryKey, riskCleared-0.01))
	if n := f.handler.count(aiops.TransitionRecoveryStarted); n != 0 {
		t.Fatalf("低于门槛差 1 秒满 %s：进恢复观察 %d 次，want 0", incidentClearedHold, n)
	}
	f.clock.Advance(time.Second)
	f.evaluate(selfRisk(boundaryKey, riskCleared-0.01))
	if n := f.handler.count(aiops.TransitionRecoveryStarted); n != 1 {
		t.Fatalf("低于门槛满 %s：进恢复观察 %d 次，want 1", incidentClearedHold, n)
	}
}
