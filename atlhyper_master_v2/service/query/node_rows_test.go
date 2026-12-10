package query

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

func nodeView(name string, mem model.HardwareStatus, disk model.HardwareStatus) model.NodeMetricsView {
	i := 0
	return model.NodeMetricsView{
		NodeMetrics:      metrics.NodeMetrics{NodeName: name},
		PrimaryDiskIndex: &i,
		Levels:           model.NodeLevels{Memory: mem, Disks: []model.NodeDiskLevels{{Usage: model.HardwareGood, Inode: model.HardwareGood, IOUtil: disk}}},
	}
}

func TestFillNodeRows(t *testing.T) {
	views := []model.NodeMetricsView{
		nodeView("node-a", model.HardwareCrit, model.HardwareWarn),
		nodeView("node-b", model.HardwareGood, model.HardwareWarn),
		nodeView("node-c", model.HardwareGood, model.HardwareGood),
		nodeView("node-x", model.HardwareUnknown, model.HardwareUnknown),
	}
	views[3].Levels.Disks[0] = model.NodeDiskLevels{Usage: model.HardwareUnknown, Inode: model.HardwareUnknown, IOUtil: model.HardwareUnknown}
	pod := func(node, phase string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{NodeName: node}, Status: cluster.PodStatus{Phase: phase}}
	}
	snap := &cluster.ClusterSnapshot{
		Nodes: []cluster.Node{
			{Summary: cluster.NodeSummary{Name: "node-a", Roles: []string{"control-plane"}}},
			{Summary: cluster.NodeSummary{Name: "node-b"}},
		},
		Pods: []cluster.Pod{pod("node-a", "Running"), pod("node-a", "Pending"), pod("node-a", "Succeeded"), pod("node-b", "Failed"), pod("", "Pending")},
		OTel: &cluster.OTelSnapshot{NodeMetricsSeries: []cluster.NodeMetricsTimeSeries{
			{NodeName: "node-a", Points: []cluster.NodeMetricsPoint{{CPUPct: 12.34, MemPct: 90.06}, {CPUPct: 13, MemPct: 91}}},
		}},
	}
	fillNodeRows(views, snap)

	a, b, c, x := views[0], views[1], views[2], views[3]
	if a.Role != "control-plane" || b.Role != "worker" || x.Role != "" {
		t.Errorf("角色 %q %q %q", a.Role, b.Role, x.Role)
	}
	if a.Pods != 2 || b.Pods != 0 {
		t.Errorf("Pod 数（不算已结束的）%d %d", a.Pods, b.Pods)
	}
	if a.FinishedPods != 1 || b.FinishedPods != 1 || c.FinishedPods != 0 {
		t.Errorf("已结束的另计 %d %d %d", a.FinishedPods, b.FinishedPods, c.FinishedPods)
	}
	if a.Series == nil || len(a.Series.CPU) != 2 || a.Series.CPU[0] != 12.3 || a.Series.Memory[0] != 90.1 || b.Series != nil {
		t.Errorf("曲线 %+v %+v", a.Series, b.Series)
	}
	if a.Status != (model.ViewStatus{Tone: model.ToneCrit, Code: model.NodeStatusMemoryTight}) {
		t.Errorf("内存吃紧优先：%+v", a.Status)
	}
	if b.Status != (model.ViewStatus{Tone: model.ToneWarn, Code: model.NodeStatusDisk}) {
		t.Errorf("磁盘：%+v", b.Status)
	}
	if c.Status.Code != model.NodeStatusOK {
		t.Errorf("正常：%+v", c.Status)
	}
	if x.Status != (model.ViewStatus{Tone: model.ToneUnknown, Code: model.NodeStatusUnknown}) {
		t.Errorf("没有读数时是未知，不是正常：%+v", x.Status)
	}
}
