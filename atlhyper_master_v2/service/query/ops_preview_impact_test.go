package query

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// n1 可分配 2 核 4Gi，已用 1 核 2Gi（两个 web Pod）→ 空 1 核 2Gi；n2 可分配 1 核 2Gi，空着；n3 封锁了不算 —— 每个 Pod 申请 500m 1Gi，共还能放 4 个
func impactPreviewSnap() *cluster.ClusterSnapshot {
	two := int32(2)
	tpl := cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: "web:1", Requests: map[string]string{"cpu": "500m", "memory": "1Gi"}}}}
	node := func(name, cpu, mem string, cordoned bool) cluster.Node {
		return cluster.Node{Summary: cluster.NodeSummary{Name: name, Ready: "True", Schedulable: !cordoned}, Spec: cluster.NodeSpec{Unschedulable: cordoned},
			Allocatable: cluster.NodeResources{CPU: cpu, Memory: mem}}
	}
	pod := func(name string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Name: name, Namespace: "shop", OwnerKind: "ReplicaSet", OwnerName: "web-7f", NodeName: "n1"},
			Status: cluster.PodStatus{Phase: "Running"}, Containers: []cluster.PodContainerDetail{{Name: "app", Requests: map[string]string{"cpu": "500m", "memory": "1Gi"}}}}
	}
	return &cluster.ClusterSnapshot{
		Nodes: []cluster.Node{node("n1", "2", "4Gi", false), node("n2", "1", "2Gi", false), node("n3", "8", "32Gi", true)},
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop", Replicas: 2, Ready: 2, Available: 2, Updated: 2},
			Spec: cluster.DeploymentSpec{Replicas: &two}, Template: tpl}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Name: "web-7f", Namespace: "shop", OwnerKind: "Deployment", OwnerName: "web"}}},
		Pods:        []cluster.Pod{pod("web-7f-a"), pod("web-7f-b")},
	}
}

// 调副本数的弹窗：填了数就给「节点还剩多少、放不放得下」（与方案同一个算法）；没填不给；重启给会替换几个 Pod
func TestOpsPreview_Impact(t *testing.T) {
	snap := impactPreviewSnap()
	scale := func(n int32) *model.OpsPreview {
		req := preq("deployment", "scale", "shop", "web")
		req.Replicas = &n
		out, err := opsPreview(snap, req)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if im := scale(5).Impact; im == nil || im.Add != 3 || im.Fits != model.FitsYes || len(im.Room) != 2 || im.Room[0].Node != "n1" || im.Room[0].Fits != 2 || im.Room[1].Fits != 2 {
		t.Errorf("调到 5 个：多 3 个，n1、n2 各还放得下 2 个：%+v", im)
	}
	if im := scale(7).Impact; im == nil || im.Fits != model.FitsNo {
		t.Errorf("调到 7 个（多 5 个）放不下：%+v", im)
	}
	if im := scale(1).Impact; im == nil || im.Remove != 1 || im.Fits != model.FitsYes {
		t.Errorf("调少：少 1 个，不用新地方：%+v", im)
	}
	if none, _ := opsPreview(snap, preq("deployment", "scale", "shop", "web")); none.Impact != nil {
		t.Errorf("还没填副本数：不给 %+v", none.Impact)
	}
	if restart, _ := opsPreview(snap, preq("deployment", "restart", "shop", "web")); restart.Impact == nil || restart.Impact.Recreate != 2 {
		t.Errorf("重启：会替换 2 个 Pod：%+v", restart.Impact)
	}
	if image, _ := opsPreview(snap, preq("deployment", "image", "shop", "web")); image.Impact != nil {
		t.Errorf("换镜像（还没填镜像）：不给 %+v", image.Impact)
	}
	if pod, _ := opsPreview(snap, preq("pod", "restart", "shop", "web-7f-a")); pod.Impact != nil {
		t.Errorf("Pod 不给 %+v", pod.Impact)
	}
}
