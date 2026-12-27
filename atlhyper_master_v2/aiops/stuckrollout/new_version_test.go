package stuckrollout

import (
	"testing"
	"time"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// 旧的都好着、个数够，坏的都不在接请求的那一版里；其中说得出是起不来的才写「新版本起不来」
func TestOldVersionServing(t *testing.T) {
	pod := func(rs, state, reason string, ready bool, restarts int32) cluster.Pod {
		status := map[bool]string{true: "True", false: "False"}[ready]
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: rs + "-" + reason, OwnerKind: "ReplicaSet", OwnerName: rs},
			Status:     cluster.PodStatus{Phase: "Running", Conditions: []cluster.PodCondition{{Type: "Ready", Status: status}}},
			Containers: []cluster.PodContainerDetail{{Name: "app", State: state, StateReason: reason, Ready: ready, RestartCount: restarts}}}
	}
	old, crashing := pod("web-1", "running", "", true, 0), pod("web-2", "waiting", "CrashLoopBackOff", false, 4)
	for _, c := range []struct {
		name  string
		pods  []cluster.Pod
		avail int32 // 能用的几个
		fresh int32 // 新版本里起来的
		total int32
		want  [2]bool // 旧的在接、新的起不来
	}{
		{"新版本反复退出，旧的在接", []cluster.Pod{old, crashing}, 1, 0, 2, [2]bool{true, true}},
		{"新版本拉不到镜像", []cluster.Pod{old, pod("web-2", "waiting", "ImagePullBackOff", false, 0)}, 1, 0, 2, [2]bool{true, true}},
		{"还在启动，说不上起不来", []cluster.Pod{old, pod("web-2", "waiting", "ContainerCreating", false, 0)}, 1, 0, 2, [2]bool{true, false}},
		{"旧的也坏了", []cluster.Pod{pod("web-1", "waiting", "CrashLoopBackOff", false, 2), crashing}, 0, 0, 2, [2]bool{}},
		{"没在换版本，是它自己反复退出", []cluster.Pod{crashing}, 0, 0, 1, [2]bool{}},
		{"新版本起来了一个", []cluster.Pod{old, pod("web-2", "running", "", true, 0), crashing}, 2, 1, 3, [2]bool{}},
		{"换回来了，没起来的那一版还没删完", []cluster.Pod{old, pod("web-2", "waiting", "CrashLoopBackOff", false, 4), pod("web-3", "waiting", "ContainerCreating", false, 0)}, 1, 0, 3, [2]bool{true, true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			updated := c.total - 1
			if c.total == 1 {
				updated = 1
			}
			rs := func(name, rev string, avail int32) cluster.ReplicaSet {
				return cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: name, OwnerKind: "Deployment", OwnerName: "web"}, Revision: rev, AvailableReplicas: avail}
			}
			snap := &cluster.ClusterSnapshot{FetchedAt: time.Now(), Pods: c.pods, ReplicaSets: []cluster.ReplicaSet{rs("web-1", "1", c.avail-c.fresh), rs("web-2", "2", c.fresh), rs("web-3", "3", 0)},
				Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "web", Replicas: 1, Available: c.avail, Updated: updated},
					Status: cluster.DeploymentStatus{Replicas: c.total}}}}
			if serving, broken := OldVersionServing("shop/deployment/web", snap); serving != c.want[0] || broken != c.want[1] {
				t.Errorf("旧的在接 %v、新的起不来 %v", serving, broken)
			}
		})
	}
	if serving, _ := OldVersionServing("shop/statefulset/web", &cluster.ClusterSnapshot{}); serving {
		t.Error("一个一个换的不算")
	}
}
