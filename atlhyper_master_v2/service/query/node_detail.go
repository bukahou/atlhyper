package query

import (
	"context"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// GetNodeDetail 单个节点：节点表那一行的全部内容 + 硬件与系统。没有快照时 ErrSnapshotNotReady；没有这个节点时 (nil, nil)
func (q *OTelQuery) GetNodeDetail(ctx context.Context, clusterID, nodeName string) (*model.NodeDetailView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	if snap == nil || snap.OTel == nil || snap.OTel.MetricsNodes == nil {
		return nil, model.ErrSnapshotNotReady
	}
	for i := range snap.OTel.MetricsNodes {
		nm := &snap.OTel.MetricsNodes[i]
		if nm.NodeName != nodeName {
			continue
		}
		views := []model.NodeMetricsView{nodeMetricsView(nm)}
		fillNodeRows(views, snap)
		return &model.NodeDetailView{Node: views[0], System: nodeSystem(snap, nodeName, nm.Uptime)}, nil
	}
	return nil, nil
}

func nodeSystem(snap *cluster.ClusterSnapshot, name string, uptime int64) model.NodeSystemInfo {
	sys := model.NodeSystemInfo{UptimeSeconds: uptime}
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		if n.Summary.Name != name {
			continue
		}
		sys.CPUCores = round1(float64(model_v3.ParseCPU(n.Capacity.CPU)) / 1000)
		sys.MemoryBytes = model_v3.ParseMemory(n.Capacity.Memory)
		sys.Arch = n.Info.Architecture
		sys.OS = n.Info.OSImage
		sys.Kernel = n.Info.KernelVersion
		sys.Kubelet = n.Info.KubeletVersion
		sys.Schedulable = n.Summary.Schedulable && !n.Spec.Unschedulable
	}
	return sys
}
