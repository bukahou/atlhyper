package resources

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// 资源页「调整副本数」：对象归 HPA 管时提醒手动调的数会被改回（只提醒、不拦）；别的动作、不归 HPA 管的不提醒
func TestOpsPreview_HPA(t *testing.T) {
	snap := previewSnap()
	snap.HPAs = []cluster.HorizontalPodAutoscaler{{Namespace: "shop", Name: "checkout-hpa", TargetKind: "Deployment", TargetName: "checkout", MinReplicas: 2, MaxReplicas: 8}}
	scale, err := opsPreview(snap, preq("deployment", "scale", "shop", "checkout"))
	if err != nil {
		t.Fatal(err)
	}
	if got := codes(scale.Warnings); len(got) != 1 || got[0] != model.PreviewHPAManaged ||
		scale.Warnings[0].Params["hpa"] != "checkout-hpa" || scale.Warnings[0].Params["min"] != int32(2) || scale.Warnings[0].Params["max"] != int32(8) {
		t.Fatalf("归 HPA 管：提醒会被改回 %+v", scale.Warnings)
	}
	if restart, _ := opsPreview(snap, preq("deployment", "restart", "shop", "checkout")); len(restart.Warnings) != 1 || restart.Warnings[0].Code != model.PreviewNotReady {
		t.Errorf("重启不受 HPA 影响：%+v", restart.Warnings)
	}
	if plain, _ := opsPreview(snap, preq("deployment", "scale", "shop", "single")); len(plain.Warnings) != 0 {
		t.Errorf("不归 HPA 管：不提醒 %+v", plain.Warnings)
	}
}
