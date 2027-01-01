package convert

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

func TestDeploymentItem_FieldMapping(t *testing.T) {
	src := &cluster.Deployment{
		Summary: cluster.DeploymentSummary{
			Name:      "web",
			Namespace: "default",
			Replicas:  3,
			Ready:     2,
			CreatedAt: time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC),
		},
		Template: cluster.PodTemplate{
			Containers: []cluster.ContainerDetail{
				{Image: "nginx:1.25"},
				{Image: "sidecar:latest"},
			},
		},
		Labels:      map[string]string{"app": "web", "env": "prod"},
		Annotations: map[string]string{"note": "test"},
	}

	item := DeploymentItemAt(src, nil)

	if item.Name != "web" {
		t.Errorf("Name = %q, want %q", item.Name, "web")
	}
	if item.Namespace != "default" {
		t.Errorf("Namespace = %q, want %q", item.Namespace, "default")
	}
	if item.Image != "nginx:1.25" {
		t.Errorf("Image = %q, want first container image %q", item.Image, "nginx:1.25")
	}
	if item.Replicas != "2/3" {
		t.Errorf("Replicas = %q, want %q", item.Replicas, "2/3")
	}
	if item.LabelCount != 2 {
		t.Errorf("LabelCount = %d, want 2", item.LabelCount)
	}
	if item.AnnoCount != 1 {
		t.Errorf("AnnoCount = %d, want 1", item.AnnoCount)
	}
}

func TestDeploymentItem_NoContainers(t *testing.T) {
	src := &cluster.Deployment{
		Summary: cluster.DeploymentSummary{
			Name:      "empty",
			Namespace: "test",
		},
		Template: cluster.PodTemplate{},
	}

	item := DeploymentItemAt(src, nil)
	if item.Image != "" {
		t.Errorf("Image = %q, want empty for no containers", item.Image)
	}
}

func TestDeploymentItems_NilInput(t *testing.T) {
	result := DeploymentItems(nil)
	if result == nil {
		t.Error("DeploymentItems(nil) should return non-nil empty slice")
	}
	if len(result) != 0 {
		t.Errorf("len = %d, want 0", len(result))
	}
}
