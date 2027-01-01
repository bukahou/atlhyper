package convert

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

func TestServiceItem_PortFormatting(t *testing.T) {
	src := &cluster.Service{
		Summary: cluster.ServiceSummary{
			Name:      "web",
			Namespace: "default",
			Type:      "NodePort",
			ClusterIP: "10.96.0.1",
			CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		Ports: []cluster.ServicePort{
			{Port: 80, NodePort: 30080, Protocol: "TCP", TargetPort: "8080"},
			{Port: 443, Protocol: "TCP", TargetPort: "8443"},
		},
		Selector: map[string]string{"app": "web"},
	}

	item := ServiceItem(src)

	if item.Ports != "80:30080/TCP→8080, 443/TCP→8443" {
		t.Errorf("Ports = %q, unexpected format", item.Ports)
	}
	if item.Protocol != "TCP" {
		t.Errorf("Protocol = %q, want %q", item.Protocol, "TCP")
	}
	if item.Type != "NodePort" {
		t.Errorf("Type = %q, want %q", item.Type, "NodePort")
	}
}

func TestServiceItem_SamePortTarget(t *testing.T) {
	src := &cluster.Service{
		Summary: cluster.ServiceSummary{
			Name:      "simple",
			Namespace: "default",
			Type:      "ClusterIP",
			CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		Ports: []cluster.ServicePort{
			{Port: 80, Protocol: "TCP", TargetPort: "80"},
		},
	}

	item := ServiceItem(src)
	// Port == TargetPort → no arrow
	if item.Ports != "80/TCP" {
		t.Errorf("Ports = %q, want %q (no arrow when port==targetPort)", item.Ports, "80/TCP")
	}
}

func TestServiceItem_NoPorts(t *testing.T) {
	src := &cluster.Service{
		Summary: cluster.ServiceSummary{
			Name:      "headless",
			Namespace: "default",
			Type:      "ClusterIP",
			ClusterIP: "None",
			CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		},
	}

	item := ServiceItem(src)
	if item.Ports != "" {
		t.Errorf("Ports = %q, want empty", item.Ports)
	}
}

func TestServiceItems_NilInput(t *testing.T) {
	result := ServiceItems(nil)
	if result == nil {
		t.Error("ServiceItems(nil) should return non-nil empty slice")
	}
	if len(result) != 0 {
		t.Errorf("len = %d, want 0", len(result))
	}
}
