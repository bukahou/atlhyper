package query

import (
	"context"

	"AtlHyper/atlhyper_master_v2/aiops"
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
	readings := nodeReadings(snap)
	if readings == nil {
		return nil, model.ErrSnapshotNotReady
	}
	for i := range readings {
		nm := &readings[i]
		if nm.NodeName != nodeName {
			continue
		}
		views := q.buildNodeViews(clusterID, snap, readings[i:i+1])
		learned := q.nodeLearned(clusterID, nodeName)
		return &model.NodeDetailView{Node: views[0], System: nodeSystem(snap, nodeName, nm.Uptime), Gauges: nodeGauges(&views[0], learned), Baselines: nodeBaselines(learned)}, nil
	}
	return nil, nil
}

// nodeChartMetrics 节点详情的图（键与节点历史曲线同一套）对应引擎里节点的哪项基线；按页面上图的先后
var nodeChartMetrics = []struct {
	chart  model.NodeChart
	metric string
}{
	{model.NodeChartCPU, "cpu_usage"},
	{model.NodeChartMemory, "memory_usage"},
	{model.NodeChartMemPressure, "psi_memory"},
	{model.NodeChartDisk, "disk_usage"},
}

// nodeLearned 这个节点在引擎里学过的各项
func (q *OTelQuery) nodeLearned(clusterID, nodeName string) usualLookup {
	var states []*aiops.BaselineState
	if q.baselines != nil {
		if b := q.baselines.GetBaseline(clusterID, aiops.EntityKey(aiops.ClusterScope, "node", nodeName)); b != nil {
			states = b.States
		}
	}
	return func(metric string) *aiops.BaselineState {
		for _, st := range states {
			if st != nil && st.MetricName == metric {
				return st
			}
		}
		return nil
	}
}

// nodeBaselines 节点各张图对应的基线学了多少（与服务详情同一个判法 aiops.UsualRangeOf：前 ColdStartMinCount 个点只学习）；
// 引擎没装、或这项还没有基线时不列
func nodeBaselines(learned usualLookup) []model.NodeChartBaseline {
	out := []model.NodeChartBaseline{}
	for _, c := range nodeChartMetrics {
		if st := learned(c.metric); st != nil {
			r := aiops.UsualRangeOf(st)
			out = append(out, model.NodeChartBaseline{Chart: c.chart, Metric: c.metric, Learning: r.Learning, Samples: r.Samples, LearnAfter: aiops.ColdStartMinCount})
		}
	}
	return out
}

func nodeSystem(snap *cluster.ClusterSnapshot, name string, uptime int64) model.NodeSystemInfo {
	sys := model.NodeSystemInfo{UptimeSeconds: uptime}
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		if n.Summary.Name != name {
			continue
		}
		milli, _ := model_v3.ParseCPU(n.Capacity.CPU) // 认不出时 0：这两项没有「不知道」的写法
		sys.CPUCores = round1(float64(milli) / 1000)
		sys.MemoryBytes, _ = model_v3.ParseMemory(n.Capacity.Memory)
		sys.Arch = n.Info.Architecture
		sys.OS = n.Info.OSImage
		sys.Kernel = n.Info.KernelVersion
		sys.Kubelet = n.Info.KubeletVersion
		sys.Schedulable = n.Summary.Schedulable && !n.Spec.Unschedulable
	}
	return sys
}
