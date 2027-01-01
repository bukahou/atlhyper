package core

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// 服务停没停：背后的工作负载要 0 个副本、或删掉了才算；要几个却一个 Pod 都没有的不算；这一类没采到时照上一次的
func TestBehindServices_Stopped(t *testing.T) {
	const service, workload, pod = "shop/service/cart@prod", "shop/deployment/cart", "shop/pod/cart-1"
	now := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	wants := func(replicas int32) *cluster.ClusterSnapshot {
		s := &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "cart", Replicas: replicas}}}}
		return s
	}
	gone := &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "web", Replicas: 1}}}}
	missed := &cluster.ClusterSnapshot{StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindDeployments}}}
	b := &behindServices{}
	step := func(snap *cluster.ClusterSnapshot, withPod bool) bool {
		pods := map[string][]string{}
		if withPod {
			pods[service] = []string{pod}
		}
		now = now.Add(10 * time.Second)
		return b.observe("c1", snap, pods, map[string]string{pod: workload}, now)[service]
	}
	for i, s := range []struct {
		snap    *cluster.ClusterSnapshot
		withPod bool
		want    bool
	}{
		{wants(0), false, false}, // 从没见过它背后是谁：不知道
		{wants(1), true, false},
		{wants(1), false, false}, // 要 1 个、一个 Pod 都没有（配额、准入拒绝）
		{missed, false, false},
		{wants(0), true, true}, // 缩到 0，Pod 还没走完
		{wants(0), false, true},
		{missed, false, true},
		{wants(1), false, false}, // 又开起来了
		{gone, false, true},      // 删掉了
	} {
		if s.snap == missed && s.snap.WorkloadsCollected("Deployment") {
			t.Fatal("这一份该是没采到 Deployment 的")
		}
		if got := step(s.snap, s.withPod); got != s.want {
			t.Errorf("第 %d 步：停着 = %v，应为 %v", i+1, got, s.want)
		}
	}
	now = now.Add(behindKeep)
	if step(gone, false); len(b.clusters["c1"]) != 0 {
		t.Error("很久没有 Pod 的不用再记")
	}
}
