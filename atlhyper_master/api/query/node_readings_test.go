package query

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

// k8sOnlySnapshot 没有装遥测的集群：两台节点，node-1 有 metrics-server 的用量，node-2 没有且没就绪
func k8sOnlySnapshot() *cluster.ClusterSnapshot {
	node := func(name, ready string) cluster.Node {
		return cluster.Node{Summary: cluster.NodeSummary{Name: name, Ready: ready, Schedulable: true},
			Capacity: cluster.NodeResources{CPU: "8", Memory: "16Gi"}, Allocatable: cluster.NodeResources{CPU: "8", Memory: "16Gi", Pods: "110"}}
	}
	measured, silent := node("node-1", "True"), node("node-2", "False")
	measured.Metrics = &cluster.NodeResourceUsage{CPU: cluster.NodeResourceMetric{Usage: "2"}, Memory: cluster.NodeResourceMetric{Usage: "4Gi"}}
	silent.Metrics = &cluster.NodeResourceUsage{}
	return &cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: time.Now(), Telemetry: cluster.TelemetryNone, Nodes: []cluster.Node{measured, silent}}
}

func queryOver(snap *cluster.ClusterSnapshot) *OTelQuery {
	return &OTelQuery{store: &querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}}
}

// 没有装遥测：节点照样列出来，CPU、内存取 metrics-server 的，其余各类标成没采到，不给零值也不判成正常
func TestNodeViews_WithoutTelemetry(t *testing.T) {
	q := queryOver(k8sOnlySnapshot())
	views, err := q.ListNodeMetricsViews(context.Background(), "c1")
	if err != nil || len(views) != 2 {
		t.Fatalf("应当有两台节点：%d %v", len(views), err)
	}
	got := views[0]
	if got.NodeName != "node-1" || got.CPU.UsagePct != 25 || got.Memory.UsagePct != 25 || got.Memory.TotalBytes != 16<<30 || got.CPU.Cores != 8 {
		t.Errorf("node-1 的用量不对：%+v %+v", got.CPU, got.Memory)
	}
	if got.Levels.CPU != model.HardwareGood || got.Levels.Memory != model.HardwareGood || got.Status.Code != model.NodeStatusOK {
		t.Errorf("量到的两项应当照常判：%+v %+v", got.Levels, got.Status)
	}
	for name, level := range map[string]model.HardwareStatus{"负载": got.Levels.CPULoad, "IO 等待": got.Levels.IOWait, "交换区": got.Levels.Swap, "OOM": got.Levels.OOMKill, "文件句柄": got.Levels.FileFD} {
		if level != model.HardwareUnknown {
			t.Errorf("%s 没有量，不该判成 %q", name, level)
		}
	}
	if got.CPULoadPerCore != nil {
		t.Error("负载没有量，不该给数")
	}
	for _, section := range []string{metrics.SectionDisks, metrics.SectionNetworks, metrics.SectionTemperature, metrics.SectionHardware, metrics.SectionPSI} {
		if !slices.Contains(got.Unavailable, section) {
			t.Errorf("%s 应当标成没采到", section)
		}
	}
	if slices.Contains(got.Unavailable, metrics.SectionCPU) || slices.Contains(got.Unavailable, metrics.SectionMemory) {
		t.Error("CPU、内存量到了")
	}
	if silent := views[1]; !slices.Contains(silent.Unavailable, metrics.SectionCPU) || !slices.Contains(silent.Unavailable, metrics.SectionMemory) || silent.Status.Code != model.NodeStatusUnknown {
		t.Errorf("没有 metrics-server 时 CPU、内存也标成没采到：%v %+v", silent.Unavailable, silent.Status)
	}

	detail, err := q.GetNodeDetail(context.Background(), "c1", "node-1")
	if err != nil || detail == nil || detail.Node.CPU.UsagePct != 25 || !detail.System.Schedulable {
		t.Errorf("节点详情：%+v %v", detail, err)
	}
	if missing, err := q.GetNodeDetail(context.Background(), "c1", "nope"); missing != nil || err != nil {
		t.Errorf("没有这台节点：%+v %v", missing, err)
	}
}

// 汇总：平均只算量到的节点；在线按 K8s 的就绪。一台都没量到时仍是「没有」，不给 0%
func TestInfraSummary_WithoutTelemetry(t *testing.T) {
	snap := k8sOnlySnapshot()
	sum, err := queryOver(snap).GetInfraSummary(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if *sum.TotalNodes != 2 || *sum.OnlineNodes != 1 || *sum.AvgCPUPct != 25 || *sum.AvgMemPct != 25 || sum.DiskPct != nil || sum.Capacity.CPUCores != 16 {
		t.Errorf("汇总不对：%+v", sum)
	}
	snap.Nodes = snap.Nodes[1:]
	if _, err := queryOver(snap).GetInfraSummary(context.Background(), "c1"); !errors.Is(err, model.ErrSnapshotNotReady) {
		t.Errorf("一台都没量到：%v", err)
	}
}

// 装了遥测而这一轮没有节点指标（采集器停了、刚装上）：不拿 metrics-server 顶上，仍说没有
func TestNodeViews_InstalledButMissing(t *testing.T) {
	snap := k8sOnlySnapshot()
	for _, telemetry := range []string{cluster.TelemetryClickHouse, ""} {
		snap.Telemetry = telemetry
		if _, err := queryOver(snap).ListNodeMetricsViews(context.Background(), "c1"); !errors.Is(err, model.ErrSnapshotNotReady) {
			t.Errorf("Agent 报 %q：%v", telemetry, err)
		}
	}
}

// 集群在上报、只是没有节点读数：节点表是空的，⛔ 不说成「这个集群还没有上报数据」
func TestNodeViews_NoReadingsIsNotNoSnapshot(t *testing.T) {
	snap := k8sOnlySnapshot()
	snap.Telemetry, snap.OTel = cluster.TelemetryClickHouse, &cluster.OTelSnapshot{MetricsSummary: metrics.SummarizeNodes(nil)}
	views, err := queryOver(snap).ListNodeMetricsViews(context.Background(), "c1")
	if err != nil || views == nil || len(views) != 0 {
		t.Errorf("要给空的一张表：%v %v", views, err)
	}
}
