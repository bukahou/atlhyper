package core

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 同一个持续崩溃的 Pod，经真实的 Processor 与引擎跑完整的「开立 → 提级 → 升级」。
// 另一个集群交错上报、同一份快照每轮再到一次、每轮插进一份早 60 秒采集的健康快照：
// 收下的轮数与各次变化的时刻都应与只有它自己按顺序上报时相同
func TestSnapshotOrder_TransitionsUnchangedByRepeatsAndLateSnapshots(t *testing.T) {
	const firstSeq = 1000 // 序号从这里起，早 60 秒那份的序号（少 6）不会落到 1 以下
	var reference []string
	for _, mode := range []string{"alone", "interleaved", "repeated", "late"} {
		t.Run(mode, func(t *testing.T) {
			m := newMergeEngine(t)
			start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
			m.clock = start.Add(-20 * time.Minute)
			m.scorer.SetClock(func() time.Time { return m.clock })
			m.engine.now = func() time.Time { return m.clock }
			var changes []string
			m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
				if tr.ClusterID == mergeCluster && tr.SubjectKey == crashSubject {
					changes = append(changes, fmt.Sprintf("%s@%s", tr.Kind, m.clock.Sub(start)))
				}
			})
			accepted := 0
			proc := processor.NewProcessor(processor.Config{Store: m.store, Now: func() time.Time { return m.clock },
				OnSnapshotReceived: func(clusterID string) {
					if clusterID == mergeCluster {
						accepted++
					}
					m.OnSnapshot(clusterID)
				}})
			send := func(s *cluster.ClusterSnapshot) {
				if err := proc.ProcessSnapshot(context.Background(), s.ClusterID, s); err != nil {
					t.Fatal(err)
				}
				proc.WaitIdle()
			}
			sc := crashLoop(20*time.Second, 15*time.Minute)
			seq := uint64(firstSeq)
			for ; !m.clock.After(start.Add(15 * time.Minute)); m.clock = m.clock.Add(crashInterval) {
				if mode != "alone" {
					other := crashScenario{}.snapshot(start, m.clock, false)
					other.ClusterID, other.AgentRunID, other.SnapshotSeq = "cluster-b", "run-b", seq
					send(other)
				}
				s := sc.snapshot(start, m.clock, false)
				s.AgentRunID, s.SnapshotSeq = "run-a", seq
				send(s)
				switch mode {
				case "repeated":
					again := sc.snapshot(start, m.clock, false)
					again.AgentRunID, again.SnapshotSeq = "run-a", seq
					send(again)
				case "late":
					// 早 60 秒（6 轮之前）采集、一直没送到的健康快照
					late := crashScenario{}.snapshot(start, m.clock.Add(-time.Minute), false)
					late.AgentRunID, late.SnapshotSeq = "run-a", seq-6
					send(late)
				}
				seq++
			}
			t.Logf("收下 %d 轮，变化 %v", accepted, changes)
			if mode == "alone" {
				reference = changes
				if !slices.ContainsFunc(changes, func(c string) bool { return len(c) > 9 && c[:9] == "escalated" }) {
					t.Fatalf("对照组没有走到升级：%v", changes)
				}
				return
			}
			if accepted != 211 {
				t.Errorf("收下 %d 轮，应与按顺序上报时相同（211）", accepted)
			}
			if !slices.Equal(changes, reference) {
				t.Errorf("变化 %v，应与按顺序上报时相同 %v", changes, reference)
			}
		})
	}
}
