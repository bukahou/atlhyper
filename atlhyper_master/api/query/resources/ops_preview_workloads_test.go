package resources

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// StatefulSet、DaemonSet 的重启弹窗：现在几个、几个就绪（没就绪的提醒），会替换几个 Pod；归 Argo 管时说明重启不会被改回
func TestOpsPreview_StatefulSetDaemonSetRestart(t *testing.T) {
	snap := previewSnap()
	snap.StatefulSets[0].Summary.Ready = 2
	snap.StatefulSets[0].Labels = map[string]string{cluster.ArgoInstanceLabel: "data-dev"}
	snap.ArgoApps = []cluster.ArgoApp{{Namespace: "argocd", Name: "data-dev", AutoSync: true}}
	snap.DaemonSets = []cluster.DaemonSet{{Summary: cluster.DaemonSetSummary{Namespace: "ops", Name: "agent", DesiredNumberScheduled: 4, NumberReady: 4}}}

	sts, err := opsPreview(snap, preq("statefulset", "restart", "data", "db"))
	if err != nil {
		t.Fatal(err)
	}
	if got := codes(sts.Facts); len(got) != 1 || got[0] != model.PreviewReplicasNow || sts.Facts[0].Params["value"] != int32(3) || sts.Facts[0].Params["ready"] != int32(2) {
		t.Errorf("StatefulSet 现在几个、几个就绪：%+v", sts.Facts)
	}
	if got := codes(sts.Warnings); len(got) != 1 || got[0] != model.PreviewNotReady {
		t.Errorf("有没就绪的要提醒：%v", got)
	}
	if sts.Impact == nil || sts.Impact.Recreate != 1 {
		t.Errorf("会替换名下的 1 个 Pod：%+v", sts.Impact)
	}
	if sts.Argo == nil || sts.Argo.Blocked || sts.Argo.Reverted {
		t.Errorf("重启不改清单：不会被改回 %+v", sts.Argo)
	}

	ds, err := opsPreview(snap, preq("daemonset", "restart", "ops", "agent"))
	if err != nil {
		t.Fatal(err)
	}
	if got := codes(ds.Facts); len(got) != 1 || ds.Facts[0].Params["value"] != int32(4) || ds.Facts[0].Params["ready"] != int32(4) || len(ds.Warnings) != 0 {
		t.Errorf("DaemonSet 应有 4 个、4 个就绪：%+v %+v", ds.Facts, ds.Warnings)
	}
	if _, err := opsPreview(snap, preq("daemonset", "restart", "ops", "nope")); err != model.ErrPreviewTargetNotFound {
		t.Errorf("找不到对象：%v", err)
	}
	if model.OpsPreviewAllowed("statefulset", "scale") || model.OpsPreviewAllowed("daemonset", "image") {
		t.Error("StatefulSet、DaemonSet 在资源页只有重启")
	}
}
