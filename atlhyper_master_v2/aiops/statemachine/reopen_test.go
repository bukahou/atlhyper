package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// 升级过的事件恢复后 30 分钟又出问题：仍是同一起（复发）
func TestReopen_EscalatedWithinWindowRecurs(t *testing.T) {
	f := newFixture(t)
	f.openIncident(svc, 0.6)
	f.recover(svc, 10*time.Minute)

	f.clock.Advance(30 * time.Minute)
	f.evaluate(selfRisk(svc, 0.3))

	got := f.handler.last(t)
	if got.Kind != aiops.TransitionRecurred || got.IncidentID != "inc-1" || got.Recurrence != 1 {
		t.Fatalf("稳定不到 1 小时：同一起复发，实际 %+v", got)
	}
}

// 升级过的事件恢复后 90 分钟又出问题（持续 2 分钟）：旧的一起按已恢复收尾并指向后一起，另开一起指向前一起，复发次数从 0 算
func TestReopen_EscalatedAfterWindowOpensNewIncident(t *testing.T) {
	f := newFixture(t)
	f.openIncident(svc, 0.6)
	f.recover(svc, 10*time.Minute)
	recoveredAt := f.clock.Now()
	before := len(f.handler.transitions)

	f.clock.Advance(90 * time.Minute)
	onset := f.clock.Now()
	f.hold(raisedHold, selfRisk(svc, 0.3))

	emitted := f.handler.transitions[before:]
	if len(emitted) != 2 {
		t.Fatalf("应发两条：旧的关闭、新的建事件，实际 %+v", emitted)
	}
	closing, created := emitted[0], emitted[1]
	if closing.Kind != aiops.TransitionClosed || closing.IncidentID != "inc-1" || closing.NextIncidentID != "inc-2" ||
		closing.FromState != aiops.StateRecovery || closing.ToState != aiops.StateStable {
		t.Errorf("旧的一起关闭并指向后一起：%+v", closing)
	}
	if want := int64(onset.Sub(recoveredAt) / time.Second); closing.StableSeconds != want {
		t.Errorf("恢复后稳定了多久：%d，want %d", closing.StableSeconds, want)
	}
	if !closing.ReachedIncident {
		t.Errorf("旧的一起仍带着升级过：%+v", closing)
	}
	if created.Kind != aiops.TransitionCreated || created.IncidentID != "inc-2" || created.PreviousIncidentID != "inc-1" ||
		created.Recurrence != 0 || created.Occurrences24h != 1 || created.ReachedIncident || created.ToState != aiops.StateWarning {
		t.Errorf("另开一起：从警告开始、指向前一起、复发次数从 0 算：%+v", created)
	}
	if !created.EpisodeStartedAt.Equal(onset) {
		t.Errorf("新的一起从这次出问题开始：%v", created.EpisodeStartedAt)
	}
	entry := f.sm.GetEntry(testCluster, svc)
	if entry.IncidentID != "inc-2" || entry.CurrentState != aiops.StateWarning || entry.RecoveryStartedAt != 0 {
		t.Errorf("条目换成新的一起：%+v", entry)
	}
	// 新的一起照常走：再恢复后 30 分钟再出问题是它自己的复发
	f.hold(5*time.Minute, selfRisk(svc, 0.05))
	f.clock.Advance(30 * time.Minute)
	f.hold(2*time.Minute, selfRisk(svc, 0.3))
	if got := f.handler.last(t); got.Kind != aiops.TransitionRecurred || got.IncidentID != "inc-2" {
		t.Errorf("新的一起的复发：%+v", got)
	}
}

// 只到警告、没升级过的事件：90 分钟后再出问题仍并在同一起（「反复」的算法不动）
func TestReopen_NeverEscalatedStaysSameIncident(t *testing.T) {
	f := newFixture(t)
	f.openWarning(svc, 0.3)
	f.recover(svc, 5*time.Minute)

	f.clock.Advance(90 * time.Minute)
	f.hold(2*time.Minute, selfRisk(svc, 0.3))

	got := f.handler.last(t)
	if got.Kind != aiops.TransitionRecurred || got.IncidentID != "inc-1" || got.Recurrence != 1 || got.Occurrences24h != 2 {
		t.Fatalf("没升级过：仍是同一起的复发，实际 %+v", got)
	}
	if f.handler.count(aiops.TransitionClosed) != 0 {
		t.Error("没升级过的不另开")
	}
}

// 重启后从库里取回恢复时刻：判同一起还是另开与没重启时一样
func TestReopen_RestoredEntryKeepsJudgement(t *testing.T) {
	for _, c := range []struct {
		name      string
		recovered time.Duration // 恢复在多久之前
		wantNew   bool
	}{
		{"恢复 30 分钟后", 30 * time.Minute, false},
		{"恢复 90 分钟后", 90 * time.Minute, true},
	} {
		f := newFixture(t)
		f.sm.RestoreEntry(&aiops.StateMachineEntry{
			ClusterID: testCluster, SubjectKey: svc, CurrentState: aiops.StateRecovery, IncidentID: "inc-9",
			ReachedIncident: true, Severity: "high", PeakRisk: 0.75, RootCause: svc,
			RecoveryStartedAt: f.clock.Now().Add(-c.recovered).Unix(),
		})
		f.evaluate(selfRisk(svc, 0.3))
		if c.wantNew {
			f.clock.Advance(raisedHold) // 另开一起与新事件一样要持续 2 分钟
			f.evaluate(selfRisk(svc, 0.3))
		}
		got := f.handler.last(t)
		if c.wantNew {
			if got.Kind != aiops.TransitionCreated || got.PreviousIncidentID != "inc-9" || f.handler.transitions[0].NextIncidentID != got.IncidentID {
				t.Errorf("%s：另开一起并互相指得到，实际 %+v", c.name, f.handler.transitions)
			}
			continue
		}
		if got.Kind != aiops.TransitionRecurred || got.IncidentID != "inc-9" {
			t.Errorf("%s：同一起复发，实际 %+v", c.name, got)
		}
	}
}

// 判断用的是与条件事件同一个门槛
func TestReopen_UsesSharedThreshold(t *testing.T) {
	f := newFixture(t)
	f.openIncident(svc, 0.6)
	f.recover(svc, 10*time.Minute)
	f.clock.Advance(time.Duration(model.IncidentRecurWithinSeconds)*time.Second - time.Second)
	f.evaluate(selfRisk(svc, 0.3))
	if got := f.handler.last(t); got.Kind != aiops.TransitionRecurred {
		t.Errorf("差 1 秒满门槛：仍是同一起，实际 %+v", got)
	}
}

// 升级过的事件恢复满 1 小时后又出问题：与全新的事件一样要持续 raisedHold（2 分钟）才另开一起；
// 新的一起从开始出问题那一刻算起，旧的一起稳定了多久也算到那一刻
func TestReopen_AfterWindowWaitsRaisedHold(t *testing.T) {
	f := newFixture(t)
	f.openIncident(svc, 0.6)
	f.recover(svc, 10*time.Minute)
	recoveredAt := f.clock.Now()
	before := len(f.handler.transitions)

	f.clock.Advance(90 * time.Minute)
	onset := f.clock.Now()
	f.evaluate(selfRisk(svc, 0.3))
	f.clock.Advance(raisedHold - 10*time.Second)
	f.evaluate(selfRisk(svc, 0.3))
	if emitted := f.handler.transitions[before:]; len(emitted) != 0 {
		t.Fatalf("不到 2 分钟不另开：%+v", emitted)
	}
	if entry := f.sm.GetEntry(testCluster, svc); entry.IncidentID != "inc-1" || entry.CurrentState != aiops.StateRecovery {
		t.Fatalf("还在旧的一起的恢复观察：%+v", entry)
	}

	f.clock.Advance(10 * time.Second)
	f.evaluate(selfRisk(svc, 0.3))
	emitted := f.handler.transitions[before:]
	if len(emitted) != 2 || emitted[0].Kind != aiops.TransitionClosed || emitted[1].Kind != aiops.TransitionCreated {
		t.Fatalf("满 2 分钟：旧的关闭、另开一起，实际 %+v", emitted)
	}
	closing, created := emitted[0], emitted[1]
	if created.IncidentID != "inc-2" || created.PreviousIncidentID != "inc-1" || closing.NextIncidentID != "inc-2" {
		t.Errorf("两起互相指得到：%+v / %+v", closing, created)
	}
	if !created.EpisodeStartedAt.Equal(onset) {
		t.Errorf("新的一起从开始出问题那一刻算：%v，want %v", created.EpisodeStartedAt, onset)
	}
	if want := int64(onset.Sub(recoveredAt) / time.Second); closing.StableSeconds != want {
		t.Errorf("旧的一起稳定了多久算到开始出问题：%d，want %d", closing.StableSeconds, want)
	}
}

// 升级过的事件恢复满 1 小时后短暂超门槛（不到 2 分钟就回落）：不另开，仍是旧的一起的恢复观察
func TestReopen_AfterWindowShortBlipDoesNotOpen(t *testing.T) {
	f := newFixture(t)
	f.openIncident(svc, 0.6)
	f.recover(svc, 10*time.Minute)
	before := len(f.handler.transitions)

	f.clock.Advance(90 * time.Minute)
	f.hold(time.Minute, selfRisk(svc, 0.3))
	f.hold(5*time.Minute, selfRisk(svc, 0.05))
	if emitted := f.handler.transitions[before:]; len(emitted) != 0 {
		t.Fatalf("短暂超门槛不另开：%+v", emitted)
	}
	if entry := f.sm.GetEntry(testCluster, svc); entry.IncidentID != "inc-1" || entry.CurrentState != aiops.StateRecovery {
		t.Errorf("仍是旧的一起的恢复观察：%+v", entry)
	}
}

// 阳性对照：没升级过的事件恢复后再出问题，照旧要持续 2 分钟才复发（同一起）
func TestReopen_NeverEscalatedStillWaitsRaisedHold(t *testing.T) {
	f := newFixture(t)
	f.openWarning(svc, 0.3)
	f.recover(svc, 5*time.Minute)
	before := len(f.handler.transitions)

	f.clock.Advance(30 * time.Minute)
	f.evaluate(selfRisk(svc, 0.3))
	if emitted := f.handler.transitions[before:]; len(emitted) != 0 {
		t.Fatalf("没升级过：不到 2 分钟不复发：%+v", emitted)
	}
	f.clock.Advance(raisedHold)
	f.evaluate(selfRisk(svc, 0.3))
	if got := f.handler.last(t); got.Kind != aiops.TransitionRecurred || got.IncidentID != "inc-1" {
		t.Errorf("满 2 分钟复发、同一起：%+v", got)
	}
}
