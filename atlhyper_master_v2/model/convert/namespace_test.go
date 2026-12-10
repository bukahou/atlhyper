package convert

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

func TestNamespaceItem_FieldMapping(t *testing.T) {
	src := &cluster.Namespace{
		Summary: cluster.NamespaceSummary{
			Name:      "production",
			CreatedAt: "2024-01-01T00:00:00Z",
		},
		Status: cluster.NamespaceStatus{Phase: "Active"},
		Resources: cluster.NamespaceResources{
			Pods: 42,
		},
		Labels:      map[string]string{"env": "prod", "team": "backend"},
		Annotations: map[string]string{"description": "prod namespace"},
	}

	item := NamespaceItem(src)

	if item.Name != "production" {
		t.Errorf("Name = %q, want %q", item.Name, "production")
	}
	if item.Status != "Active" {
		t.Errorf("Status = %q, want %q", item.Status, "Active")
	}
	if item.PodCount != 42 {
		t.Errorf("PodCount = %d, want 42", item.PodCount)
	}
	if item.LabelCount != 2 {
		t.Errorf("LabelCount = %d, want 2", item.LabelCount)
	}
	if item.AnnotationCount != 1 {
		t.Errorf("AnnotationCount = %d, want 1", item.AnnotationCount)
	}
}

func TestNamespaceItems_NilInput(t *testing.T) {
	result := NamespaceItems(nil)
	if result == nil {
		t.Error("NamespaceItems(nil) should return non-nil empty slice")
	}
	if len(result) != 0 {
		t.Errorf("len = %d, want 0", len(result))
	}
}
