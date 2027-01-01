package core

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// coldNodeKey 一个刚接入的节点（基线从零学起）
var coldNodeKey = aiops.EntityKey(aiops.ClusterScope, "node", "node-a")

// runColdNode 经真实的引擎与状态机，按 10 秒一份快照从这个节点的第一个点起跑 total；cpu(at) 是第 at 时的 CPU 使用率。
// 返回这个节点上的事件变化（kind@从开始算的时刻）
func runColdNode(t *testing.T, total time.Duration, cpu func(at time.Duration) float64) []string {
	t.Helper()
	m := newMergeEngine(t)
	start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	m.clock = start
	m.scorer.SetClock(func() time.Time { return m.clock })
	m.engine.now = func() time.Time { return m.clock }
	var changes []string
	m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		if tr.SubjectKey == coldNodeKey {
			changes = append(changes, string(tr.Kind)+"@"+m.clock.Sub(start).String())
		}
	})
	for at := time.Duration(0); at <= total; at += 10 * time.Second {
		m.clock = start.Add(at)
		node := cluster.Node{Summary: cluster.NodeSummary{Name: "node-a", Ready: "True"},
			Metrics: &cluster.NodeResourceUsage{CPU: cluster.NodeResourceMetric{UtilPct: cpu(at)}, Memory: cluster.NodeResourceMetric{UtilPct: 40}}}
		pod := cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-a", NodeName: "node-a"},
			Status: cluster.PodStatus{Phase: "Running"}, Containers: []cluster.PodContainerDetail{{Name: "app", Ready: true, State: "running"}}}
		snap := &cluster.ClusterSnapshot{ClusterID: mergeCluster, FetchedAt: m.clock, Nodes: []cluster.Node{node}, Pods: []cluster.Pod{pod}}
		if err := m.store.SetSnapshot(mergeCluster, snap); err != nil {
			t.Fatal(err)
		}
		m.OnSnapshot(mergeCluster)
	}
	return changes
}

// 刚接入就持续 95%：从第一个点起算，过了防抖（60 秒）有触线信号，再按开事件的持续要求（2 分钟）开立——
// 不再等学满 100 个点（10 秒一份要 16 分 40 秒）
func TestColdStartHardLine_SustainedNodeCPUOpensEarly(t *testing.T) {
	changes := runColdNode(t, 10*time.Minute, func(time.Duration) float64 { return 95 })
	t.Logf("变化 %v", changes)
	if !slices.Contains(changes, "created@3m0s") {
		t.Errorf("持续 95%% 应在第 3 分钟开立（60 秒防抖 + 2 分钟持续）：%v", changes)
	}
}

// 刚接入时 90 秒的高负载（启动时正常的那种）之后回落：不开事件
func TestColdStartHardLine_StartupBurstNoIncident(t *testing.T) {
	changes := runColdNode(t, 10*time.Minute, func(at time.Duration) float64 {
		if at <= 90*time.Second {
			return 100
		}
		return 20
	})
	if len(changes) != 0 {
		t.Errorf("启动时 90 秒的高负载不应开事件：%v", changes)
	}
}
