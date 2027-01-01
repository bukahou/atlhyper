package resources

import (
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

func previewSnap() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout", Replicas: 3, Ready: 2},
				Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: "app:v1"}, {Name: "proxy", Image: "proxy:v2"}}}},
			{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "single", Replicas: 1, Ready: 1}},
		},
		ReplicaSets: []cluster.ReplicaSet{
			{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: "single-7d9f", OwnerKind: "Deployment", OwnerName: "single"}},
		},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "data", Name: "db", Replicas: 3}}},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "single-7d9f-a", NodeName: "n1", OwnerKind: "ReplicaSet", OwnerName: "single-7d9f"}, Status: cluster.PodStatus{Phase: "Running"}},
			{Summary: cluster.PodSummary{Namespace: "data", Name: "db-0", NodeName: "n1", OwnerKind: "StatefulSet", OwnerName: "db"}, Status: cluster.PodStatus{Phase: "Running"}},
			{Summary: cluster.PodSummary{Namespace: "tmp", Name: "bare", NodeName: "n1"}, Status: cluster.PodStatus{Phase: "Running"}},
			{Summary: cluster.PodSummary{Namespace: "tmp", Name: "done", NodeName: "n1"}, Status: cluster.PodStatus{Phase: "Succeeded"}},
		},
		Nodes: []cluster.Node{
			{Summary: cluster.NodeSummary{Name: "n1"}},
			{Summary: cluster.NodeSummary{Name: "n2"}, Spec: cluster.NodeSpec{Unschedulable: true}},
		},
	}
}

func preq(kind, action, namespace, name string) model.OpsPreviewRequest {
	return model.OpsPreviewRequest{Kind: kind, Action: action, Namespace: namespace, Name: name}
}

func codes(ps []model.Phrase) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.Code)
	}
	return out
}

func TestOpsPreview_Deployment(t *testing.T) {
	snap := previewSnap()
	scale, _ := opsPreview(snap, preq("deployment", "scale", "shop", "checkout"))
	if got := codes(scale.Facts); len(got) != 1 || got[0] != model.PreviewReplicasNow || scale.Facts[0].Params["value"] != int32(3) || scale.Facts[0].Params["ready"] != int32(2) {
		t.Fatalf("调副本的事实：%+v", scale.Facts)
	}
	if len(scale.Warnings) != 0 {
		t.Errorf("调副本不提醒没就绪：%+v", scale.Warnings)
	}
	restart, _ := opsPreview(snap, preq("deployment", "restart", "shop", "checkout"))
	if got := codes(restart.Warnings); len(got) != 1 || got[0] != model.PreviewNotReady {
		t.Errorf("重启时现在就有没就绪的要提醒：%v", got)
	}
	image, _ := opsPreview(snap, preq("deployment", "image", "shop", "checkout"))
	if len(image.Containers) != 2 || image.Containers[1] != (model.PreviewContainer{Name: "proxy", Image: "proxy:v2"}) {
		t.Errorf("换镜像列出容器：%+v", image.Containers)
	}
	if len(restart.Containers) != 0 || restart.Containers == nil {
		t.Errorf("其余动作的容器是空数组：%+v", restart.Containers)
	}
	// sidecar 也列出来、标明：还不能在这里换它的镜像，页面照着说
	findDeployment(snap, "shop", "checkout").Template.Sidecars = []cluster.ContainerDetail{{Name: "store", Image: "store:v1"}}
	image, _ = opsPreview(snap, preq("deployment", "image", "shop", "checkout"))
	if len(image.Containers) != 3 || image.Containers[0].Sidecar || image.Containers[2] != (model.PreviewContainer{Name: "store", Image: "store:v1", Sidecar: true}) {
		t.Errorf("sidecar 排在最后、标明：%+v", image.Containers)
	}
}

func TestOpsPreview_PodOwner(t *testing.T) {
	snap := previewSnap()
	for name, c := range map[string]struct {
		ns, pod   string
		owner     string
		warnCodes []string
	}{
		"经 ReplicaSet 找到只有 1 个副本的 Deployment": {"shop", "single-7d9f-a", "deployment/single", []string{model.PreviewOnlyInstance}},
		"3 个副本的 StatefulSet 不提醒":              {"data", "db-0", "statefulset/db", []string{}},
		"没有控制器":                               {"tmp", "bare", "", []string{model.PreviewNoOwner}},
	} {
		out, err := opsPreview(snap, preq("pod", "restart", c.ns, c.pod))
		if err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		if c.owner != "" {
			if len(out.Facts) != 1 || out.Facts[0].Code != model.PreviewOwner || out.Facts[0].Params["kind"].(string)+"/"+out.Facts[0].Params["name"].(string) != c.owner {
				t.Errorf("%s：事实 %+v", name, out.Facts)
			}
		}
		if got := codes(out.Warnings); len(got) != len(c.warnCodes) || (len(got) > 0 && got[0] != c.warnCodes[0]) {
			t.Errorf("%s：提醒 %v", name, got)
		}
	}
}

func TestOpsPreview_Node(t *testing.T) {
	snap := previewSnap()
	cordon, _ := opsPreview(snap, preq("node", "cordon", "", "n1"))
	if cordon.Facts[0].Code != model.PreviewPodsOnNode || cordon.Facts[0].Params["count"] != 3 || len(cordon.Warnings) != 0 {
		t.Errorf("封锁 n1（已结束的 Pod 不算）：%+v %+v", cordon.Facts, cordon.Warnings)
	}
	again, _ := opsPreview(snap, preq("node", "cordon", "", "n2"))
	if got := codes(again.Warnings); len(got) != 1 || got[0] != model.PreviewAlreadyCordoned {
		t.Errorf("已经封锁的再封锁：%v", got)
	}
	un, _ := opsPreview(snap, preq("node", "uncordon", "", "n1"))
	if got := codes(un.Warnings); len(got) != 1 || got[0] != model.PreviewNotCordoned {
		t.Errorf("没封锁的解除封锁：%v", got)
	}
}

func TestOpsPreview_Errors(t *testing.T) {
	snap := previewSnap()
	if _, err := opsPreview(snap, preq("deployment", "restart", "shop", "nope")); !errors.Is(err, model.ErrPreviewTargetNotFound) {
		t.Errorf("找不到对象：%v", err)
	}
	q := &K8sQuery{store: &querytest.MockStoreForOverview{}}
	if _, err := q.GetOpsPreview(t.Context(), "c1", preq("statefulset", "scale", "data", "db")); !errors.Is(err, model.ErrPreviewNotAllowed) {
		t.Errorf("不在允许名单里：%v", err)
	}
	if out, err := q.GetOpsPreview(t.Context(), "c1", preq("node", "cordon", "", "n1")); out != nil || err != nil {
		t.Errorf("没有快照时返回 nil, nil：%v %v", out, err)
	}
}
