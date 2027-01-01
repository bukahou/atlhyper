package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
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

// 重启后从库里取回的条目没有「最近依据都采到」的记录：第一轮不按缺口判，正在计的保持期照旧算完（与改之前一样）
func TestEvidence_RestoredEntryNotTreatedAsGap(t *testing.T) {
	for name, lastFresh := range map[string]int64{"重启后取回": 0, "内存里一直在、5 分钟没依据": testEpoch.Add(-5 * time.Minute).Unix()} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.sm.RestoreEntry(&aiops.StateMachineEntry{
				ClusterID: testCluster, SubjectKey: svc, CurrentState: aiops.StateWarning, IncidentID: "inc-9",
				ConditionMetSince: testEpoch.Add(-5 * time.Minute).Unix(), ConditionTarget: aiops.StateRecovery, LastFreshAt: lastFresh,
			})
			f.evaluate(selfRisk(svc, 0.05))
			got := f.state(svc)
			t.Logf("状态 %s", got)
			if lastFresh == 0 && got != aiops.StateRecovery {
				t.Errorf("取回的条目照旧算完保持期，应进入恢复观察：%s", got)
			}
			if lastFresh != 0 && got != aiops.StateWarning {
				t.Errorf("依据断了 5 分钟，保持期应从这一轮重新计：%s", got)
			}
		})
	}
}

// 回落时主体所依据的某一路采集断了：不进恢复观察；断得比容许的缺口长，采集回来后从那一轮重新计保持期。
// 缺口给事件详情读（EvidenceGapsOf），回来后清掉
func TestEvidence_ClearingWaitsForCollection(t *testing.T) {
	f := newFixture(t)
	f.openWarning(svc, 0.3)
	id := f.sm.GetEntry(testCluster, svc).IncidentID
	gap := aiops.EvidenceGap{Source: aiops.SourceAPMServices, State: aiops.EvidenceNotCollected}
	blocked := func() *aiops.SubjectRisk {
		sr := selfRisk(svc, 0.05)
		sr.Evidence = &aiops.SubjectEvidence{FreshRFinal: 0.05, Gaps: []aiops.EvidenceGap{gap}}
		return sr
	}
	f.evaluate(selfRisk(svc, 0.05)) // 回落开始计
	f.advance(80*time.Second, blocked())
	f.advance(80*time.Second, blocked())
	if gaps := f.sm.EvidenceGapsOf(testCluster, svc, id); len(gaps) != 1 || gaps[0].Source != aiops.SourceAPMServices {
		t.Fatalf("缺口应给事件详情读：%v", gaps)
	}
	f.advance(5*time.Minute, blocked())
	if f.state(svc) != aiops.StateWarning {
		t.Fatalf("所依据的一路没采到，不应进入恢复观察：%s", f.state(svc))
	}
	// 采集回来（10 秒后第一轮）：离上一次依据都采到已超过容许的缺口，从那一轮重新计 5 分钟
	f.advance(4*time.Minute, selfRisk(svc, 0.05))
	if f.state(svc) != aiops.StateWarning || f.sm.EvidenceGapsOf(testCluster, svc, id) != nil {
		t.Fatalf("重新计的 5 分钟还没满、缺口应已清掉：%s", f.state(svc))
	}
	f.advance(time.Minute+snapshotStep, selfRisk(svc, 0.05))
	if f.state(svc) != aiops.StateRecovery {
		t.Fatalf("采集回来满 5 分钟应进入恢复观察：%s", f.state(svc))
	}
}

// 主体的实体刚换了键、新键的基线还在从零学（Relearning）：风险降下来也不进恢复观察，计时不当成缺口；
// 学完之后（不再标 Relearning）照常回落。抬升照常（这一轮的风险就是新证据）
func TestEvidence_RelearningHoldsClearing(t *testing.T) {
	f := newFixture(t)
	f.openWarning(svc, 0.3)
	id := f.sm.GetEntry(testCluster, svc).IncidentID
	relearning := func(r float64) *aiops.SubjectRisk {
		sr := selfRisk(svc, r)
		sr.Evidence = &aiops.SubjectEvidence{FreshRFinal: r, Relearning: true}
		return sr
	}
	f.hold(10*time.Minute, relearning(0.05))
	if f.state(svc) != aiops.StateWarning {
		t.Fatalf("基线还在学，不应进入恢复观察：%s", f.state(svc))
	}
	if gaps := f.sm.EvidenceGapsOf(testCluster, svc, id); gaps != nil {
		t.Fatalf("不算采集断了，不应有缺口：%v", gaps)
	}
	f.hold(6*time.Minute, selfRisk(svc, 0.05))
	if f.state(svc) != aiops.StateRecovery {
		t.Fatalf("学完之后照常回落：%s", f.state(svc))
	}
}

// 阳性对照：OpenIncidentOf 只给没结束的事件
func TestOpenIncidentOf(t *testing.T) {
	f := newFixture(t)
	if id := f.sm.OpenIncidentOf(testCluster, svc); id != "" {
		t.Fatalf("没有条目：%q", id)
	}
	f.openWarning(svc, 0.3)
	if id := f.sm.OpenIncidentOf(testCluster, svc); id == "" || id != f.sm.GetEntry(testCluster, svc).IncidentID {
		t.Fatalf("警告中的事件：%q", id)
	}
	if id := f.sm.OpenIncidentOf("other", svc); id != "" {
		t.Fatalf("别的集群：%q", id)
	}
}
