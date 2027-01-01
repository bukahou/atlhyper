package core

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// 人缩到 0 的服务，域名打不开是应该的；从 0 开回来的头几分钟也是。工作负载被删掉的不算：路由还指着它
func TestBehindServices_Emptied(t *testing.T) {
	const service, pod, workload = "shop/service/cart", "shop/pod/cart-1", "shop/deployment/cart"
	b, now := &behindServices{}, time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	see := func(replicas int32, there bool, pods ...string) {
		snap := &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{}}
		if there {
			snap.Deployments = append(snap.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Name: "cart", Namespace: "shop", Replicas: replicas}})
		}
		b.observe("east", snap, map[string][]string{service: pods}, map[string]string{pod: workload}, now)
	}
	check := func(what string, want bool) {
		t.Helper()
		if got := b.emptied("east", service, now); got != want {
			t.Errorf("%s：得 %v", what, got)
		}
	}
	see(1, true, pod)
	check("平时", false)
	now = now.Add(time.Minute)
	see(0, true)
	check("缩到 0", true)
	now = now.Add(30 * time.Hour)
	see(0, true)
	check("缩到 0 过了一天多", true)
	now = now.Add(time.Minute)
	see(1, true)
	check("刚开回来", true)
	now = now.Add(6 * time.Minute)
	see(1, true)
	check("开回来六分钟了", false)
	see(0, false)
	check("工作负载删掉了", false)
}
