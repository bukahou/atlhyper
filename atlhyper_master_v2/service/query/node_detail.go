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
		return &model.NodeDetailView{Node: views[0], System: nodeSystem(snap, nodeName, nm.Uptime), Baselines: q.nodeBaselines(clusterID, nodeName)}, nil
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

// nodeBaselines 节点各张图对应的基线学了多少（与服务详情同一个判法 aiops.UsualRangeOf：前 ColdStartMinCount 个点只学习）；
// 引擎没装、或这项还没有基线时不列
func (q *OTelQuery) nodeBaselines(clusterID, nodeName string) []model.NodeChartBaseline {
	out := []model.NodeChartBaseline{}
	if q.baselines == nil {
		return out
	}
	b := q.baselines.GetBaseline(clusterID, aiops.EntityKey(aiops.ClusterScope, "node", nodeName))
	if b == nil {
		return out
	}
	for _, c := range nodeChartMetrics {
		for _, st := range b.States {
			if st == nil || st.MetricName != c.metric {
				continue
			}
			r := aiops.UsualRangeOf(st)
			out = append(out, model.NodeChartBaseline{Chart: c.chart, Metric: c.metric, Learning: r.Learning, Samples: r.Samples, LearnAfter: aiops.ColdStartMinCount})
			break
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
