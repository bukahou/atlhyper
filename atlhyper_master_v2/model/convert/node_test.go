package convert

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

func TestNodeItem_UnitConversion(t *testing.T) {
	src := cluster.Node{
		Summary: cluster.NodeSummary{
			Name:        "node-1",
			Ready:       "True",
			Schedulable: true,
		},
		Capacity: cluster.NodeResources{
			CPU:    "4",
			Memory: "8Gi",
		},
		Addresses: cluster.NodeAddresses{InternalIP: "10.0.0.1"},
		Info: cluster.NodeInfo{
			OSImage:      "Ubuntu 22.04",
			Architecture: "amd64",
		},
	}

	result := NodeItem(&src)

	if result.Name != "node-1" {
		t.Errorf("Name: got %q, want %q", result.Name, "node-1")
	}
	if !result.Ready {
		t.Error("Ready: got false, want true")
	}
	if result.CPUCores != 4.0 {
		t.Errorf("CPUCores: got %f, want 4.0", result.CPUCores)
	}
	if result.MemoryGiB != 8.0 {
		t.Errorf("MemoryGiB: got %f, want 8.0", result.MemoryGiB)
	}
}

func TestNodeItem_MillicoreCPU(t *testing.T) {
	src := cluster.Node{
		Capacity: cluster.NodeResources{CPU: "500m"},
	}
	result := NodeItem(&src)
	if result.CPUCores != 0.5 {
		t.Errorf("CPUCores: got %f, want 0.5", result.CPUCores)
	}
}

func TestCpuToFloat(t *testing.T) {
	tests := []struct {
		input string
		want  float64
	}{
		{"4", 4.0},
		{"500m", 0.5},
		{"4000m", 4.0},
		{"", 0.0},
	}
	for _, tt := range tests {
		got := cpuToFloat(tt.input)
		if got != tt.want {
			t.Errorf("cpuToFloat(%q): got %f, want %f", tt.input, got, tt.want)
		}
	}
}

func TestMemToGiB(t *testing.T) {
	tests := []struct {
		input string
		want  float64
	}{
		{"8Gi", 8.0},
		{"1073741824", 1.0}, // 1 GiB in bytes
		{"", 0.0},
	}
	for _, tt := range tests {
		got := memToGiB(tt.input)
		if got != tt.want {
			t.Errorf("memToGiB(%q): got %f, want %f", tt.input, got, tt.want)
		}
	}
}
