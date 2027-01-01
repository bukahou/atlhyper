package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// lowTraffic 主体风险带上低流量服务失败信号的升级依据：other 是去掉这些信号后别的信号的风险，newFailure 是这一轮有没有新的失败
func lowTraffic(sr *aiops.SubjectRisk, other float64, newFailure bool) *aiops.SubjectRisk {
	sr.Evidence = &aiops.SubjectEvidence{FreshRFinal: sr.RFinal, LowTraffic: &aiops.LowTrafficEvidence{OtherRFinal: other, NewFailure: newFailure}}
	return sr
}

// 低流量服务的失败撑着、开立之后没有新依据：升级的保持期满了也不升级，计时不清零；
// 之后来了新的失败，当轮就升级
func TestLowTraffic_EscalationWaitsForNewFailure(t *testing.T) {
	f := newFixture(t)
	f.openWarning(svc, 0.3)
	f.hold(10*time.Minute, lowTraffic(selfRisk(svc, 0.9), 0, false))
	if f.state(svc) != aiops.StateWarning {
		t.Fatalf("没有新依据不应升级：%s", f.state(svc))
	}
	met := f.sm.GetEntry(testCluster, svc).ConditionMetSince
	if met == 0 {
		t.Fatal("升级的保持期应照常计着")
	}
	f.clock.Advance(10 * time.Second)
	f.evaluate(lowTraffic(selfRisk(svc, 0.9), 0, true))
	if f.state(svc) != aiops.StateIncident {
		t.Fatalf("开立之后有了新的失败，保持期早已满，应当轮升级：%s", f.state(svc))
	}
}

// 被连带的对象变多（引擎经 NoteNewEvidence 记下）算新依据；不在进行中的事件、别的集群的同号不记
func TestLowTraffic_NoteNewEvidence(t *testing.T) {
	f := newFixture(t)
	f.openWarning(svc, 0.3)
	f.hold(6*time.Minute, lowTraffic(selfRisk(svc, 0.9), 0, false))
	id := f.sm.GetEntry(testCluster, svc).IncidentID
	f.sm.NoteNewEvidence("another-cluster", id)
	f.clock.Advance(10 * time.Second)
	f.evaluate(lowTraffic(selfRisk(svc, 0.9), 0, false))
	if f.state(svc) != aiops.StateWarning {
		t.Fatalf("别的集群的同号不算：%s", f.state(svc))
	}
	f.sm.NoteNewEvidence(testCluster, id)
	f.clock.Advance(10 * time.Second)
	f.evaluate(lowTraffic(selfRisk(svc, 0.9), 0, false))
	if f.state(svc) != aiops.StateIncident {
		t.Fatalf("被连带的对象变多之后应升级：%s", f.state(svc))
	}
}

// 同时有别的信号自己到了警告的程度：照常升级（不压掉别的信号）；别的信号只有一点点时不算
func TestLowTraffic_OtherSignalBacksEscalation(t *testing.T) {
	for name, tc := range map[string]struct {
		other float64
		want  aiops.EntityState
	}{
		"别的信号到了警告的程度": {0.3, aiops.StateIncident},
		"别的信号很弱":      {0.1, aiops.StateWarning},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.openWarning(svc, 0.3)
			f.hold(6*time.Minute, lowTraffic(selfRisk(svc, 0.9), tc.other, false))
			if got := f.state(svc); got != tc.want {
				t.Errorf("状态 %s，应为 %s", got, tc.want)
			}
		})
	}
}

// 开立那一轮之前的失败不算开立之后的新依据；复发后新依据从复发起重新记
func TestLowTraffic_NewEvidenceResetsOnOpenAndRecurrence(t *testing.T) {
	f := newFixture(t)
	f.hold(2*time.Minute, lowTraffic(selfRisk(svc, 0.3), 0, true)) // 开立前一直有新的失败
	f.wantKinds(aiops.TransitionCreated)
	if f.sm.GetEntry(testCluster, svc).NewEvidenceSinceOpen {
		t.Fatal("开立那一轮及之前的失败不算开立之后的新依据")
	}
	f.evaluate(lowTraffic(selfRisk(svc, 0.3), 0, true)) // 开立之后的新失败
	if !f.sm.GetEntry(testCluster, svc).NewEvidenceSinceOpen {
		t.Fatal("开立之后的新失败应记下")
	}
	f.hold(5*time.Minute, selfRisk(svc, 0.05)) // 回落进恢复观察
	if f.state(svc) != aiops.StateRecovery {
		t.Fatalf("前置条件：应进入恢复观察：%s", f.state(svc))
	}
	f.hold(2*time.Minute, lowTraffic(selfRisk(svc, 0.3), 0, false)) // 复发
	if f.state(svc) != aiops.StateWarning || f.sm.GetEntry(testCluster, svc).NewEvidenceSinceOpen {
		t.Fatalf("复发后新依据应重新记：%s %+v", f.state(svc), f.sm.GetEntry(testCluster, svc))
	}
}

// 上线那一刻在途的事件：重启后取回的条目没有新依据的记录——
// 警告中的、只有旧失败撑着的不升级；已升级的照旧停在事件中；恢复观察中的照旧回落、期满关闭，不误开、不误升级
func TestLowTraffic_InFlightAtDeploy(t *testing.T) {
	f := newFixture(t)
	f.sm.RestoreEntry(&aiops.StateMachineEntry{ClusterID: testCluster, SubjectKey: svc, CurrentState: aiops.StateWarning,
		IncidentID: "inc-w", Severity: aiops.SeverityFromRisk(0.9), ConditionMetSince: testEpoch.Add(-10 * time.Minute).Unix(), ConditionTarget: aiops.StateIncident})
	f.sm.RestoreEntry(&aiops.StateMachineEntry{ClusterID: testCluster, SubjectKey: "shop/service/gateway", CurrentState: aiops.StateIncident,
		IncidentID: "inc-i", Severity: aiops.SeverityFromRisk(0.9), ReachedIncident: true})
	f.sm.RestoreEntry(&aiops.StateMachineEntry{ClusterID: testCluster, SubjectKey: "shop/service/cart", CurrentState: aiops.StateRecovery,
		IncidentID: "inc-r", ReachedIncident: true, RecoveryStartedAt: testEpoch.Add(-47 * time.Hour).Unix()})
	f.hold(6*time.Minute,
		lowTraffic(selfRisk(svc, 0.9), 0, false),
		lowTraffic(selfRisk("shop/service/gateway", 0.9), 0, false),
		selfRisk("shop/service/cart", 0))
	f.wantKinds()
	if f.state(svc) != aiops.StateWarning || f.state("shop/service/gateway") != aiops.StateIncident || f.state("shop/service/cart") != aiops.StateRecovery {
		t.Fatalf("在途的事件不应因规则改了而转换：%s %s %s", f.state(svc), f.state("shop/service/gateway"), f.state("shop/service/cart"))
	}
	f.clock.Advance(time.Hour)
	f.sm.CheckRecoveryToStable(f.ctx)
	f.wantKinds(aiops.TransitionClosed)
}
