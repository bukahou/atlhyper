package convert

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

func TestWorkloadStatus(t *testing.T) {
	for _, c := range []struct {
		desired, ready, updated int32
		code                    string
		tone                    model.Tone
	}{
		{0, 0, 0, model.WorkloadStopped, model.ToneOK},
		{3, 1, 1, model.WorkloadUpdating, model.ToneWarn},
		{3, 0, 3, model.WorkloadDown, model.ToneCrit},
		{3, 2, 3, model.WorkloadDegraded, model.ToneWarn},
		{3, 3, 3, model.WorkloadReady, model.ToneOK},
	} {
		if got := WorkloadStatus(c.desired, c.ready, c.updated); got.Code != c.code || got.Tone != c.tone {
			t.Errorf("%+v → %+v", c, got)
		}
	}
}

func TestDeploymentItemAt_UpdatedAtAndReady(t *testing.T) {
	created := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	done := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	rollout := time.Date(2026, 11, 29, 9, 0, 0, 0, time.FixedZone("JST", 9*3600))
	three := int32(3)
	d := &cluster.Deployment{
		Summary: cluster.DeploymentSummary{Name: "checkout", Namespace: "shop", Replicas: 3, Ready: 3, Updated: 3, CreatedAt: created},
		Spec:    cluster.DeploymentSpec{Replicas: &three},
		Status: cluster.DeploymentStatus{Conditions: []cluster.DeploymentCondition{
			{Type: "Available", Status: "True", LastUpdateTime: done.Add(time.Hour)}, {Type: "Progressing", Status: "True", Reason: "NewReplicaSetAvailable", LastUpdateTime: done}}},
	}
	got := DeploymentItemAt(d, map[string]time.Time{"shop/deployment/checkout": rollout})
	if got.UpdatedAt != "2026-11-29T00:00:00Z" || got.ReadyText != "3 / 3" || got.Status.Code != model.WorkloadReady {
		t.Errorf("有发布记录：%+v", got)
	}
	if got := DeploymentItemAt(d, nil); got.UpdatedAt != "2026-11-20T00:00:00Z" {
		t.Errorf("没有记录时取 K8s 记的最近一次发布有进展的时刻：%s", got.UpdatedAt)
	}
	for name, conditions := range map[string][]cluster.DeploymentCondition{
		"没有发布进度（没有设时限）": nil,
		"那一刻是暂停，不是发布":   {{Type: "Progressing", Status: "Unknown", Reason: "DeploymentPaused", LastUpdateTime: done}},
	} {
		d.Status.Conditions = conditions
		if got := DeploymentItemAt(d, nil); got.UpdatedAt != "2026-10-01T00:00:00Z" {
			t.Errorf("%s：取创建时间：%s", name, got.UpdatedAt)
		}
	}
}

func TestStatefulSetItemAt_ImageAndStorage(t *testing.T) {
	s := &cluster.StatefulSet{
		Summary:  cluster.StatefulSetSummary{Name: "inventory-db", Namespace: "data", Replicas: 1, Ready: 1, Updated: 1},
		Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Image: "postgres:16"}, {Image: "exporter:1"}}},
		Spec:     cluster.StatefulSetSpec{VolumeClaimTemplates: []cluster.VolumeClaimTemplate{{Name: "data", Storage: "20Gi"}, {Name: "wal", Storage: "5Gi"}}},
	}
	got := StatefulSetItemAt(s, nil)
	if got.Image != "postgres:16" || got.Storage != "data 20Gi · wal 5Gi" || got.ReadyText != "1 / 1" {
		t.Errorf("%+v", got)
	}
}
