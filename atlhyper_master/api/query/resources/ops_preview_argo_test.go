package resources

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// checkout 归 Argo 应用 shop-dev 管（按给定的同步策略）
func argoPreviewSnap(autoSync, selfHeal bool) *cluster.ClusterSnapshot {
	snap := previewSnap()
	snap.Deployments[0].Labels = map[string]string{cluster.ArgoInstanceLabel: "shop-dev"}
	snap.ArgoApps = []cluster.ArgoApp{{Namespace: "argocd", Name: "shop-dev", AutoSync: autoSync, SelfHeal: selfHeal, RepoURL: "https://git.example.com/infra.git", Path: "apps/shop"}}
	return snap
}

// 资源页的操作弹窗：对象归 Argo 管时，与方案同一个判断说会不会被改回（开了自动同步也算很快改回）；
// 还没填副本数时只给判断、不给 git 里该改成什么
func TestOpsPreview_Argo(t *testing.T) {
	snap := argoPreviewSnap(true, false)
	scale, err := opsPreview(snap, preq("deployment", "scale", "shop", "checkout"))
	if err != nil {
		t.Fatal(err)
	}
	if a := scale.Argo; a == nil || !a.Blocked || a.App != "argocd/shop-dev" || !a.AutoSync || len(a.GitEdits) != 0 {
		t.Fatalf("开了自动同步、还没填副本数：会被改回、不给值 %+v", scale.Argo)
	}
	four := int32(4)
	req := preq("deployment", "scale", "shop", "checkout")
	req.Replicas = &four
	if typed, _ := opsPreview(snap, req); typed.Argo == nil || len(typed.Argo.GitEdits) != 1 || typed.Argo.GitEdits[0] != (model.PlanGitEdit{Field: "spec.replicas", Value: "4"}) {
		t.Errorf("填了副本数：git 里改成 4：%+v", typed.Argo)
	}
	if image, _ := opsPreview(snap, preq("deployment", "image", "shop", "checkout")); image.Argo == nil || !image.Argo.Blocked || len(image.Argo.GitEdits) != 0 {
		t.Errorf("换镜像：会被改回（镜像还没填，不给值）：%+v", image.Argo)
	}
	if restart, _ := opsPreview(snap, preq("deployment", "restart", "shop", "checkout")); restart.Argo == nil || restart.Argo.Blocked || restart.Argo.Reverted {
		t.Errorf("重启不改清单，不会被改回：%+v", restart.Argo)
	}
	if manual, _ := opsPreview(argoPreviewSnap(false, false), preq("deployment", "scale", "shop", "checkout")); manual.Argo == nil || manual.Argo.Blocked || !manual.Argo.Reverted {
		t.Errorf("没开自动同步：照常生效，下次同步改回：%+v", manual.Argo)
	}
	if plain, _ := opsPreview(snap, preq("deployment", "scale", "shop", "single")); plain.Argo != nil {
		t.Errorf("不归 Argo 管：没有这一段 %+v", plain.Argo)
	}
	if pod, _ := opsPreview(snap, preq("pod", "restart", "shop", "single-7d9f-a")); pod.Argo != nil {
		t.Errorf("Pod 与节点的操作不看 Argo：%+v", pod.Argo)
	}
}
