package core

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 0–60 秒每 10 秒一份新鲜的 Pod 异常（CrashLoopBackOff），之后 6 份里 Pod 是 Agent 沿用的上一份：
// 沿用的数据不能单独补完开立的 2 分钟；全部新鲜、或只有无关的一类（ConfigMap）没采到时照常开立
func TestEvidenceGap_ReusedPodsDoNotCompleteHold(t *testing.T) {
	for _, mode := range []string{"fresh", "reused", "unrelated_kind"} {
		t.Run(mode, func(t *testing.T) {
			m := newMergeEngine(t)
			base := m.clock
			const key = "shop/deployment/gateway"
			for i := 0; i <= 12; i++ {
				m.clock = base.Add(time.Duration(i) * 10 * time.Second)
				snap := mergeSnap("")
				snap.OTel = nil // 只看 Pod 这一路
				snap.FetchedAt = m.clock
				if i > 6 && mode != "fresh" {
					kind := cluster.StaleKindPods
					if mode == "unrelated_kind" {
						kind = cluster.StaleKindConfigMaps
					}
					snap.StaleKinds = []cluster.StaleKind{{Kind: kind, LastSuccessAt: base.Add(time.Minute)}}
				}
				m.round(t, snap)
				if i == 6 {
					s := m.sm.GetEntry(mergeCluster, key)
					if s == nil || s.IncidentID != "" || s.ConditionMetSince == 0 {
						t.Fatal("前置条件：第一分钟只应开始计时")
					}
				}
			}
			opened := slices.Contains(m.createdSubjects(), key)
			t.Logf("Pod 数据=%s 开立=%t", mode, opened)
			if mode == "reused" && opened {
				t.Error("沿用的旧 Pod 数据补完了开立的保持期")
			}
			if mode != "reused" && !opened {
				t.Error("无关的一类没采到不应挡住有新证据的开立")
			}
		})
	}
}

// 已在警告、Deployment 还在，之后 15 份快照里 Pod 一直没采到（Agent 标了不可用）：不当成对象已删除、不进恢复观察。
// 对照：Pod 这一类采到了、列表为空（对象真的没了）时照旧按删除进入恢复观察
func TestEvidenceGap_PodsNotCollectedNotGone(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		name := "collected_empty"
		if unavailable {
			name = "not_collected"
		}
		t.Run(name, func(t *testing.T) {
			m := newMergeEngine(t)
			for range 4 {
				m.round(t, mergeSnap("-dev"))
			}
			entry := m.sm.GetEntry(mergeCluster, "shop/deployment/gateway")
			if entry == nil || entry.CurrentState != aiops.StateWarning {
				t.Fatal("前置条件：Deployment 应在警告")
			}
			id := entry.IncidentID
			gone := false
			m.SubscribeTransitions(func(x aiops.IncidentTransition) {
				if x.IncidentID == id && x.Kind == aiops.TransitionRecoveryStarted {
					gone = x.SubjectGone
				}
			})
			first := m.clock
			for i := 0; i <= 14; i++ {
				m.clock = first.Add(time.Duration(i) * 10 * time.Second)
				snap := mergeSnap("-dev")
				snap.Pods = nil
				if unavailable {
					snap.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindPods, Unavailable: true, LastSuccessAt: first.Add(-70 * time.Second)}}
				}
				m.round(t, snap)
			}
			row, _ := m.incidentStore.GetIncident(context.Background(), id)
			if row == nil {
				t.Fatal("前置条件：事件应在库里")
			}
			t.Logf("Pod 没采到=%t 按删除=%t 状态=%s", unavailable, gone, row.State)
			if unavailable && (gone || row.State == aiops.StateRecovery) {
				t.Error("Pod 没采到被当成了对象已删除")
			}
			if !unavailable && (!gone || row.State != aiops.StateRecovery) {
				t.Error("Pod 采到且为空时应照旧按对象已删除进入恢复观察")
			}
		})
	}
}

// 服务已因高错误率在警告、K8s 对象都还在，之后 7 轮（每分钟一份）快照不带 OTel：缺 OTel 不当成恢复。
// 链路名与 K8s 名相同、带后缀两种都测
func TestEvidenceGap_MissingOTelNotRecovery(t *testing.T) {
	for _, suffix := range []string{"-dev", ""} {
		t.Run("trace_name="+suffix, func(t *testing.T) {
			m := newMergeEngine(t)
			key := "shop/service/gateway" + suffix
			for range 4 {
				m.round(t, mergeSnap(suffix))
			}
			before := m.sm.GetEntry(mergeCluster, key)
			if before == nil || before.CurrentState != aiops.StateWarning {
				t.Fatalf("前置条件：服务应在警告：%+v", before)
			}
			id := before.IncidentID
			for range 7 {
				snap := mergeSnap(suffix)
				snap.OTel = nil
				m.round(t, snap)
			}
			stored, _ := m.incidentStore.GetIncident(context.Background(), id)
			if stored == nil {
				t.Fatal("前置条件：事件应在库里")
			}
			t.Logf("缺 OTel 7 分钟后状态=%s", stored.State)
			if stored.State == aiops.StateRecovery || stored.State == aiops.StateStable {
				t.Error("缺 OTel 不能当成服务恢复或已删除")
			}
			// 事件详情（与 AI 读到的同一份）带上这一项证据不足：服务统计没采到、最后可信时间
			detail, _ := m.GetIncidentDetail(context.Background(), id)
			if detail == nil || len(detail.EvidenceGaps) == 0 || detail.EvidenceGaps[0].Source != aiops.SourceAPMServices ||
				detail.EvidenceGaps[0].State != aiops.EvidenceNotCollected || detail.EvidenceGaps[0].LastSuccessAt == nil {
				t.Errorf("事件详情应带服务统计没采到与最后可信时间：%+v", detail.EvidenceGaps)
			}
		})
	}
}

// 升级后风险回落，两个低风险样本之间 12 分钟没有任何评估（超过 10 分钟的保持期、短于失联门槛）：
// 第二个样本不直接完成恢复；从它起重新计保持期
func TestEvidenceGap_LongSilenceRestartsHold(t *testing.T) {
	e := newIncidentEngine(openIncidentRepo(t))
	now := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)
	e.sm.SetClock(func() time.Time { return now })
	sample := func(v float64) {
		e.sm.Evaluate(context.Background(), "c1", map[string]*aiops.SubjectRisk{apiSubject: apiRisk(podRisk(podA, v))})
	}
	for range 9 {
		sample(.9)
		now = now.Add(time.Minute)
	}
	sample(0)
	now = now.Add(12 * time.Minute)
	sample(0)
	entry := e.sm.GetEntry("c1", apiSubject)
	t.Logf("两次低风险样本相隔 12 分钟，状态=%s", entry.CurrentState)
	if entry.CurrentState == aiops.StateRecovery {
		t.Error("中间没有样本的 12 分钟被当成了连续的回落")
	}
}

// podsRun 只看 Pod 这一路（不带 OTel）：每 10 秒一份快照，edit 改第 i 份（从 0 起）
func podsRun(t *testing.T, rounds int, edit func(i int, base time.Time, snap *cluster.ClusterSnapshot)) (*mergeEngine, time.Time) {
	t.Helper()
	m := newMergeEngine(t)
	base := m.clock
	for i := 0; i < rounds; i++ {
		m.clock = base.Add(time.Duration(i) * 10 * time.Second)
		snap := mergeSnap("")
		snap.OTel = nil
		snap.FetchedAt = m.clock
		edit(i, base, snap)
		m.round(t, snap)
	}
	return m, base
}

// reusePods 这一份的 Pod 是沿用的（上次真采到在 lastOK）
func reusePods(snap *cluster.ClusterSnapshot, lastOK time.Time) {
	snap.StaleKinds = append(snap.StaleKinds, cluster.StaleKind{Kind: cluster.StaleKindPods, LastSuccessAt: lastOK})
}

// 短缺口容忍：保持期中间 Pod 沿用 60 秒（6 份），新证据回来那一轮从原起点算已满 2 分钟，照常开立
func TestEvidenceGap_ShortGapKeepsHold(t *testing.T) {
	m, base := podsRun(t, 14, func(i int, base time.Time, snap *cluster.ClusterSnapshot) {
		if i >= 7 && i <= 12 {
			reusePods(snap, base.Add(time.Minute))
		}
	})
	created := m.createdSubjects()
	t.Logf("开立 %v（最后一份在 %s）", created, m.clock.Add(-time.Minute).Sub(base))
	if !slices.Contains(created, "shop/deployment/gateway") {
		t.Error("60 秒的沿用在容许的缺口内，新证据回来后应照常开立")
	}
}

// 长缺口停表：中间 Pod 沿用 2 分钟（12 份），这 2 分钟不算进保持期，新证据回来后接着计，不立即开立
func TestEvidenceGap_LongGapPausesHold(t *testing.T) {
	const key = "shop/deployment/gateway"
	m, base := podsRun(t, 21, func(i int, base time.Time, snap *cluster.ClusterSnapshot) {
		if i >= 3 && i <= 14 {
			reusePods(snap, base.Add(20*time.Second))
		}
	})
	entry := m.sm.GetEntry(mergeCluster, key)
	t.Logf("3m20s 时：开立 %v、计时起点 %s", m.createdSubjects(), time.Unix(entry.ConditionMetSince, 0).Sub(base.Truncate(time.Second)))
	if len(m.createdSubjects()) != 0 {
		t.Error("沿用的 2 分钟不该算进保持期（从 Pod 传到风险的服务也一样）")
	}
	// 沿用之前看到了 20 秒，新证据在 2m30s 回来：起点往后挪到 2m10s
	if got := time.Unix(entry.ConditionMetSince, 0).Sub(base); got < 128*time.Second || got > 132*time.Second {
		t.Errorf("计时起点 %v 应是 2m10s 前后", got)
	}
}

// 正常缩容到 0：Pod 这一类采到了、名下没有 Pod，照旧按对象已删除进入恢复观察
func TestEvidenceGap_ScaleToZeroStillGone(t *testing.T) {
	m := newMergeEngine(t)
	for range 4 {
		m.round(t, mergeSnap(""))
	}
	id := m.incidentOf("shop/deployment/gateway")
	if id == "" {
		t.Fatal("前置条件：Deployment 应有事件")
	}
	gone := false
	m.SubscribeTransitions(func(x aiops.IncidentTransition) {
		if x.IncidentID == id && x.Kind == aiops.TransitionRecoveryStarted {
			gone = x.SubjectGone
		}
	})
	for range 3 {
		snap := mergeSnap("")
		snap.Deployments[0].Summary.Replicas = 0
		snap.Pods = slices.DeleteFunc(snap.Pods, func(p cluster.Pod) bool { return p.Summary.Name == "gateway-7d-a" })
		m.round(t, snap)
	}
	if !gone {
		t.Error("缩容到 0、Pod 采到了：应照旧按对象已删除进入恢复观察")
	}
}

// 滚动换 Pod：旧 Pod 换成新版本的 Pod（仍在崩溃），Pod 都采到了：主体一直在，不当删除、不恢复
func TestEvidenceGap_RollingPodKeepsIncident(t *testing.T) {
	m := newMergeEngine(t)
	for range 4 {
		m.round(t, mergeSnap(""))
	}
	id := m.incidentOf("shop/deployment/gateway")
	for range 4 {
		snap := mergeSnap("")
		snap.ReplicaSets = append(snap.ReplicaSets, snap.ReplicaSets[0])
		snap.ReplicaSets[len(snap.ReplicaSets)-1].Name = "gateway-8e"
		snap.Pods[0].Summary.Name, snap.Pods[0].Summary.OwnerName = "gateway-8e-b", "gateway-8e"
		m.round(t, snap)
	}
	if got := m.incidentOf("shop/deployment/gateway"); got != id || id == "" {
		t.Errorf("滚动换 Pod 后应还是同一起进行中的事件：%q / %q", got, id)
	}
}

// 采集恢复：Pod 没采到的那几分钟停在警告，之后 Pod 采到且已正常：照常按回落计 5 分钟进入恢复观察（不按删除）
func TestEvidenceGap_RecoversAfterCollectionResumes(t *testing.T) {
	m := newMergeEngine(t)
	for range 4 {
		m.round(t, mergeSnap(""))
	}
	id := m.incidentOf("shop/deployment/gateway")
	var kinds []string
	m.SubscribeTransitions(func(x aiops.IncidentTransition) {
		if x.IncidentID == id {
			kinds = append(kinds, string(x.Kind))
			if x.SubjectGone {
				kinds = append(kinds, "gone")
			}
		}
	})
	start := m.clock
	healthy := func() *cluster.ClusterSnapshot {
		snap := mergeSnap("")
		snap.Pods[0].Containers = []cluster.PodContainerDetail{{Name: "app", State: "running", Ready: true}}
		return snap
	}
	for i := 0; i < 18; i++ { // 3 分钟 Pod 没采到
		m.clock = start.Add(time.Duration(i) * 10 * time.Second)
		snap := healthy()
		snap.Pods = nil
		snap.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindPods, Unavailable: true, LastSuccessAt: start}}
		m.round(t, snap)
	}
	if len(kinds) != 0 {
		t.Fatalf("Pod 没采到期间不应有变化：%v", kinds)
	}
	resumed := start.Add(3 * time.Minute)
	for i := 0; i <= 31; i++ { // 采到了、已正常：5 分 10 秒
		m.clock = resumed.Add(time.Duration(i) * 10 * time.Second)
		m.round(t, healthy())
	}
	t.Logf("变化 %v", kinds)
	if !slices.Equal(kinds, []string{string(aiops.TransitionRecoveryStarted)}) {
		t.Errorf("采集恢复后应照常进入恢复观察（不按删除）：%v", kinds)
	}
}

// 从没带过 OTel 的集群（没接 OTel）：不算 OTel 各路断了，与现在一样；带过之后这一份没带才算没采到
func TestEvidenceGap_OTelNeverSeenIsNotAGap(t *testing.T) {
	var seen otelPresence
	snap := mergeSnap("")
	snap.OTel = nil
	if gaps := sourceGaps(snap, seen.observe("c1", snap, time.Now()), telemetrygap.State{}); len(gaps) != 0 {
		t.Fatalf("从没带过 OTel 不算断：%v", gaps)
	}
	withOTel := mergeSnap("")
	seen.observe("c1", withOTel, time.Now())
	gaps := sourceGaps(snap, seen.observe("c1", snap, time.Now()), telemetrygap.State{})
	if g, ok := gaps[aiops.SourceAPMServices]; !ok || g.State != aiops.EvidenceNotCollected || g.LastSuccessAt == nil {
		t.Fatalf("带过之后没带应算没采到、带最后可信时间：%+v", gaps)
	}
	if gaps := sourceGaps(snap, seen.observe("c2", snap, time.Now()), telemetrygap.State{}); len(gaps) != 0 {
		t.Fatalf("各集群各记：%v", gaps)
	}
}

// Agent 标了服务列表这一路是沿用的（查询失败、补回上一份）：主控把这一路当这一轮没取到——
// 读数回到正常也不认回落（12 分钟里没有变化）；不带标记的旧版 Agent 与现在一样，5 分钟后进入恢复观察
func TestEvidenceGap_AgentMarkedReusedServices(t *testing.T) {
	const key = "shop/service/gateway"
	for _, marked := range []bool{true, false} {
		t.Run(map[bool]string{true: "标了沿用", false: "旧版Agent"}[marked], func(t *testing.T) {
			m := newMergeEngine(t)
			for range 4 {
				m.round(t, mergeSnap(""))
			}
			id := m.incidentOf(key)
			if id == "" {
				t.Fatal("前置条件：服务应在警告")
			}
			var kinds []string
			m.SubscribeTransitions(func(x aiops.IncidentTransition) {
				if x.IncidentID == id {
					kinds = append(kinds, string(x.Kind))
				}
			})
			for range 12 {
				snap := mergeSnap("")
				snap.OTel.APMServices[0].SuccessRate = 1
				if marked {
					snap.OTel.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalAPMServices, LastSuccessAt: m.clock.Add(-time.Hour)}}
				}
				m.round(t, snap)
			}
			t.Logf("12 分钟里的变化 %v", kinds)
			if marked && len(kinds) != 0 {
				t.Errorf("沿用的服务列表不应认回落：%v", kinds)
			}
			if !marked && !slices.Equal(kinds, []string{string(aiops.TransitionRecoveryStarted)}) {
				t.Errorf("旧版 Agent 应与现在一样进入恢复观察：%v", kinds)
			}
			if marked {
				detail, err := m.GetIncidentDetail(context.Background(), id)
				if err != nil {
					t.Fatal(err)
				}
				gaps := detail.EvidenceGaps
				if len(gaps) == 0 || gaps[0].State != aiops.EvidenceReused || gaps[0].LastSuccessAt == nil {
					t.Errorf("详情应带服务统计沿用与最后可信时间：%+v", gaps)
				}
			}
		})
	}
}
