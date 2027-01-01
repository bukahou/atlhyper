package query

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

func TestNodeSystem(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Nodes: []cluster.Node{
		{Summary: cluster.NodeSummary{Name: "node-a", Schedulable: true}, Spec: cluster.NodeSpec{Unschedulable: true},
			Capacity: cluster.NodeResources{CPU: "8", Memory: "32Gi"},
			Info:     cluster.NodeInfo{Architecture: "amd64", OSImage: "Ubuntu 24.04", KernelVersion: "6.8.0", KubeletVersion: "v1.33.4"}},
	}}
	got := nodeSystem(snap, "node-a", 3600)
	if got.CPUCores != 8 || got.MemoryBytes != 32<<30 || got.Arch != "amd64" || got.OS != "Ubuntu 24.04" || got.Kernel != "6.8.0" || got.Kubelet != "v1.33.4" || got.UptimeSeconds != 3600 {
		t.Errorf("%+v", got)
	}
	if got.Schedulable {
		t.Error("被封锁的节点不能接新 Pod")
	}
	if missing := nodeSystem(snap, "node-x", 0); missing.Arch != "" || missing.CPUCores != 0 {
		t.Errorf("K8s 里没有这个节点时留空：%+v", missing)
	}
}
