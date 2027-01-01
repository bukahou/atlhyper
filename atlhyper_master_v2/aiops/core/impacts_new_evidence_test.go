package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 被连带的对象比上一轮多了（调用方失败、入口、对外的域名探测）：记成这起事件开立之后的新依据；
// 这个进程第一次算这起事件时就有的（刚开立、主控刚启动）不算多了
func TestImpacts_GrowthNotedAsNewEvidence(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	latched := func(e *engine) bool { return e.sm.GetEntry(impactCluster, coSubject).NewEvidenceSinceOpen }
	warning := func(e *engine) {
		e.sm.RestoreEntry(&aiops.StateMachineEntry{ClusterID: impactCluster, SubjectKey: coSubject, CurrentState: aiops.StateWarning,
			IncidentID: coIncident, EpisodeStartedAt: t0.Unix(), RootCause: coPod})
	}

	t.Run("第二轮才多了对象", func(t *testing.T) {
		e := impactEngine(t, fixedProbes{impactHost: 3}, t0)
		warning(e)
		impactRound(e, impactSnap(4), t0.Add(10*time.Second)) // 门槛以下：没有被连带的
		if latched(e) {
			t.Fatal("没有多出对象不应记")
		}
		impactRound(e, impactSnap(27), t0.Add(20*time.Second))
		if !latched(e) {
			t.Fatal("被连带的对象变多应记成新依据")
		}
	})
	t.Run("第一次算时就有", func(t *testing.T) {
		e := impactEngine(t, fixedProbes{impactHost: 3}, t0)
		warning(e)
		impactRound(e, impactSnap(27), t0.Add(10*time.Second))
		impactRound(e, impactSnap(27), t0.Add(20*time.Second))
		if latched(e) {
			t.Fatal("第一次算时就有的对象不算开立之后变多")
		}
	})
}
