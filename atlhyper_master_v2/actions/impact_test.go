package actions

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func node(name, cpu, mem string, cordoned bool) cluster.Node {
	return cluster.Node{Summary: cluster.NodeSummary{Name: name, Ready: "True", Schedulable: !cordoned}, Spec: cluster.NodeSpec{Unschedulable: cordoned},
		Allocatable: cluster.NodeResources{CPU: cpu, Memory: mem}}
}

func pod(name, ns, ownerKind, owner, nodeName, cpu, mem string) cluster.Pod {
	return cluster.Pod{Summary: cluster.PodSummary{Name: name, Namespace: ns, OwnerKind: ownerKind, OwnerName: owner, NodeName: nodeName},
		Status:     cluster.PodStatus{Phase: "Running"},
		Containers: []cluster.PodContainerDetail{{Name: "app", Requests: map[string]string{"cpu": cpu, "memory": mem}}}}
}

// n1：可分配 2 核 4Gi，已申请 1.5 核 3Gi → 空 500m 1Gi；n2：可分配 1 核 2Gi，已申请 500m 1Gi → 空 500m 1Gi；n3 封锁了不算
func impactSnap() *cluster.ClusterSnapshot {
	two := int32(2)
	tpl := cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: "web:1", Requests: map[string]string{"cpu": "500m", "memory": "1Gi"}}}}
	return &cluster.ClusterSnapshot{
		Nodes: []cluster.Node{node("n1", "2", "4Gi", false), node("n2", "1", "2Gi", false), node("n3", "8", "32Gi", true)},
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop", Replicas: 2, Available: 2, Updated: 2},
			Spec: cluster.DeploymentSpec{Replicas: &two}, Template: tpl}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: modelv3.CommonMeta{Name: "web-7f", Namespace: "shop", OwnerKind: "Deployment", OwnerName: "web"}}},
		DaemonSets: []cluster.DaemonSet{{Summary: cluster.DaemonSetSummary{Name: "agent", Namespace: "ops", DesiredNumberScheduled: 2},
			Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: "agent:1", Requests: map[string]string{"cpu": "100m", "memory": "128Mi"}}}}}},
		Pods: []cluster.Pod{
			pod("web-7f-a", "shop", "ReplicaSet", "web-7f", "n1", "500m", "1Gi"),
			pod("web-7f-b", "shop", "ReplicaSet", "web-7f", "n2", "500m", "1Gi"),
			pod("other", "shop", "", "", "n1", "1", "2Gi"),
			pod("agent-1", "ops", "DaemonSet", "agent", "n1", "0", "0"),
			pod("agent-2", "ops", "DaemonSet", "agent", "n2", "0", "0"),
		},
	}
}

func webChange(kind string) model.PlanChange {
	return model.PlanChange{Kind: kind, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "web"}, Container: "app"}
}

func TestImpactOf(t *testing.T) {
	snap := impactSnap()

	up := webChange(model.ChangeScale)
	up.Replicas = ptr32(4)
	im := impactOf(snap, up)
	if im.Add != 2 || im.Need != 2 || im.Fits != model.FitsYes || len(im.Room) != 2 || im.Room[0].Node != "n1" || im.Room[0].Fits != 1 || im.Room[0].CPUFreeMilli != 500 {
		t.Errorf("调到 4 个：多 2 个，两个节点各放得下 1 个：%+v", im)
	}
	up.Replicas = ptr32(5)
	if im := impactOf(snap, up); im.Fits != model.FitsNo {
		t.Errorf("调到 5 个放不下：%+v", im)
	}

	// Deployment 滚动更新：同时多出 25%（向上取整，至少 1）个新 Pod，按改完的申请算
	more := webChange(model.ChangeSetResources)
	more.Requests = map[string]string{"memory": "2Gi"}
	im = impactOf(snap, more)
	if im.Recreate != 2 || im.Need != 1 || im.PodMemoryBytes != 2<<30 || im.Fits != model.FitsNo {
		t.Errorf("申请调到 2Gi：滚动时多出的 1 个放不下：%+v", im)
	}
	if im := impactOf(snap, webChange(model.ChangeRestart)); im.Recreate != 2 || im.Need != 1 || im.Fits != model.FitsYes {
		t.Errorf("重启：多出的 1 个按现在的申请放得下：%+v", im)
	}

	// 改完上限低于申请：提醒（Agent 会拒绝）
	low := webChange(model.ChangeSetResources)
	low.Limits = map[string]string{"memory": "512Mi"}
	if im := impactOf(snap, low); len(im.Warnings) != 1 || im.Warnings[0].Code != model.PlanLimitBelowRequest || im.Warnings[0].Params["key"] != "memory" {
		t.Errorf("上限低于申请：%+v", im.Warnings)
	}

	// DaemonSet 先删后建，每个 Pod 在原节点上看：腾出旧 Pod 的申请后放不放得下
	ds := model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "DaemonSet", Namespace: "ops", Name: "agent"}, Container: "app", Requests: map[string]string{"memory": "1Gi"}}
	if im := impactOf(snap, ds); im.Recreate != 2 || im.Need != 0 || im.Fits != model.FitsYes {
		t.Errorf("DaemonSet 申请 1Gi：两个节点都空 1Gi：%+v", im)
	}
	ds.Requests = map[string]string{"memory": "2Gi"}
	if im := impactOf(snap, ds); im.Fits != model.FitsNo || strings.Join(im.Short, ",") != "n1,n2" {
		t.Errorf("DaemonSet 申请 2Gi：两个节点都放不下：%+v", im)
	}

	// 节点的可分配量没采到：说不准
	snap.Nodes = []cluster.Node{node("n1", "", "", false)}
	if im := impactOf(snap, up); im.Fits != model.FitsUnknown {
		t.Errorf("没有可分配量：%+v", im)
	}
}

// 有一项的写法认不出：放不放得下说不准，不拿 0 去算；剩多少不知道的节点不列出来
func TestImpactOf_UnknownQuantityIsNotZero(t *testing.T) {
	scale := webChange(model.ChangeScale)
	scale.Replicas = ptr32(4)

	other := impactSnap()
	other.Pods[2].Containers[0].Requests["memory"] = "two-gigs" // n1 上另一个 Pod 的申请认不出
	if im := impactOf(other, scale); im.Fits != model.FitsUnknown || len(im.Room) != 1 || im.Room[0].Node != "n2" {
		t.Errorf("n1 剩多少不知道：%+v", im)
	}

	alloc := impactSnap()
	alloc.Nodes[1].Allocatable.Memory = "two-gigs"
	if im := impactOf(alloc, scale); im.Fits != model.FitsUnknown || len(im.Room) != 1 || im.Room[0].Node != "n1" {
		t.Errorf("n2 可分配多少不知道：%+v", im)
	}

	self := impactSnap()
	self.Deployments[0].Template.Containers[0].Requests["cpu"] = "half"
	if im := impactOf(self, scale); im.Fits != model.FitsUnknown || len(im.Room) != 0 || im.Add != 2 {
		t.Errorf("新 Pod 要多少不知道：%+v", im)
	}
}

// 对象现在的值是不是方案设的值：按数量比，K8s 认的写法都认；两个写法不同又认不出的不算一样
func TestCurrentMatches_QuantitiesByValue(t *testing.T) {
	for _, tc := range []struct {
		current, want string
		match         bool
	}{
		{"1Gi", "1024Mi", true},
		{"65536k", "65536000", true},
		{"1P", "65536k", false},
		{"64GB", "32GB", false},
	} {
		snap := impactSnap()
		snap.Deployments[0].Template.Containers[0].Requests["memory"] = tc.current
		c := webChange(model.ChangeSetResources)
		c.Requests = map[string]string{"memory": tc.want}
		if match, known := currentMatches(snap, c); match != tc.match || !known {
			t.Errorf("现在 %s、方案 %s：相同 %v（判得了 %v），应为 %v", tc.current, tc.want, match, known, tc.match)
		}
	}
}
