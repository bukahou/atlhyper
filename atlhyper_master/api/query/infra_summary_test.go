package query

import (
	"testing"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

func infraPod(ns, phase, reqCPU, reqMem, cpu, mem string) cluster.Pod {
	return cluster.Pod{
		Summary:    cluster.PodSummary{Namespace: ns},
		Status:     cluster.PodStatus{Phase: phase, CPUUsage: cpu, MemoryUsage: mem},
		Containers: []cluster.PodContainerDetail{{Requests: map[string]string{"cpu": reqCPU, "memory": reqMem}}},
	}
}

func TestInfraSummary(t *testing.T) {
	node := func(cpu, mem, pods string) cluster.Node {
		return cluster.Node{
			Capacity:    cluster.NodeResources{CPU: cpu, Memory: mem},
			Allocatable: cluster.NodeResources{CPU: cpu, Memory: mem, Pods: pods},
		}
	}
	snap := &cluster.ClusterSnapshot{
		Nodes: []cluster.Node{node("4", "8Gi", "110"), node("4", "8Gi", "50")},
		Pods: []cluster.Pod{
			infraPod("shop", "Running", "1", "2Gi", "800m", "4Gi"),
			infraPod("shop", "Pending", "1", "2Gi", "", ""),
			infraPod("data", "Running", "2", "4Gi", "200m", "512Mi"),
			infraPod("data", "Succeeded", "8", "8Gi", "4", "8Gi"), // 已结束的不算
			infraPod("idle", "Running", "0", "0", "", ""),
		},
		OTel: &cluster.OTelSnapshot{
			MetricsSummary: &metrics.Summary{TotalNodes: 2, OnlineNodes: 2, AvgCPUPct: 18},
			MetricsNodes: []metrics.NodeMetrics{
				{Disks: []metrics.NodeDisk{{MountPoint: "/", TotalBytes: 100, AvailBytes: 60}}},
				{Disks: []metrics.NodeDisk{{MountPoint: "/", TotalBytes: 300, AvailBytes: 100}}},
			},
		},
	}
	got := infraSummary(snap)

	if *got.TotalNodes != 2 || *got.AvgCPUPct != 18 || got.MaxCPUTemp != nil {
		t.Errorf("节点那几项照上报的；没有节点报温度时为 null：%+v", got.NodeUsage)
	}
	if got.Capacity.CPUCores != 8 || got.Capacity.MemoryBytes != 16<<30 || got.Capacity.DiskBytes != 400 {
		t.Errorf("总量 %+v", got.Capacity)
	}
	if got.DiskPct == nil || *got.DiskPct != 60 {
		t.Errorf("磁盘 (40+200)/400 = 60%%：%v", got.DiskPct)
	}
	if got.Requested.CPUPct != 50 || got.Requested.MemoryPct != 50 {
		t.Errorf("申请 4 核 / 8 核、8Gi / 16Gi：%+v", got.Requested)
	}
	if got.Pods.Running != 3 || got.Pods.Capacity != 160 || got.Pods.PerNodeMax != 110 {
		t.Errorf("Pod 槽位 %+v", got.Pods)
	}
	// 资源页签数的是全部 Pod（含已结束的），这里写明在跑之外还有几个
	if got.Pods.Total != 5 || got.Pods.Finished != 1 || got.Pods.NotRunning != 1 {
		t.Errorf("共 5 个：在跑 3、已结束 1、没跑起来 1：%+v", got.Pods)
	}
	if len(got.Namespaces) != 3 {
		t.Fatalf("命名空间 %+v", got.Namespaces)
	}
	shop, data, idle := got.Namespaces[0], got.Namespaces[1], got.Namespaces[2]
	if shop.Name != "shop" || shop.Pods != 2 || *shop.CPUPct != 10 || *shop.MemoryPct != 25 {
		t.Errorf("shop 排第一（内存 25%%）：%+v cpu=%v mem=%v", shop, *shop.CPUPct, *shop.MemoryPct)
	}
	if data.Name != "data" || *data.CPUPct != 2.5 || *data.MemoryPct != 3.1 {
		t.Errorf("data：cpu=%v mem=%v", *data.CPUPct, *data.MemoryPct)
	}
	if idle.Name != "idle" || idle.CPUPct != nil || idle.MemoryPct != nil {
		t.Errorf("没有 metrics-server 读数时为 null，⛔ 不当成 0：%+v", idle)
	}
}

func TestInfraSummary_NoDisks(t *testing.T) {
	got := infraSummary(&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{MetricsSummary: &metrics.Summary{}}})
	if got.DiskPct != nil || got.Requested.CPUPct != 0 || len(got.Namespaces) != 0 {
		t.Errorf("%+v", got)
	}
}

// 装了遥测而没有节点读数（刚装好、节点上的采集停了）：上报来的是全零的概览。平均与最高给空，⛔ 不说成 0%；
// 有几台、几台在线 K8s 知道，照它说；连节点都没列到时两项也给空：「0 台在线」与「不知道有几台」分得开
func TestInfraSummary_NoNodeReadings(t *testing.T) {
	ready := cluster.Node{Summary: cluster.NodeSummary{Ready: "True"}, Capacity: cluster.NodeResources{CPU: "4", Memory: "8Gi"}}
	snap := &cluster.ClusterSnapshot{Telemetry: cluster.TelemetryClickHouse, Nodes: []cluster.Node{ready, {}},
		OTel: &cluster.OTelSnapshot{MetricsSummary: metrics.SummarizeNodes(nil)}}
	got := infraSummary(snap)
	if got == nil {
		t.Fatal("K8s 那几项照样给")
	}
	if got.HasReadings() || got.AvgCPUPct != nil || got.AvgMemPct != nil || got.MaxCPUPct != nil || got.MaxMemPct != nil || got.MaxCPUTemp != nil {
		t.Errorf("没有读数的要给空：%+v", got.NodeUsage)
	}
	if got.TotalNodes == nil || *got.TotalNodes != 2 || got.OnlineNodes == nil || *got.OnlineNodes != 1 || got.Capacity.CPUCores != 4 {
		t.Errorf("有几台、几台在线按 K8s：%+v %+v", got.NodeUsage, got.Capacity)
	}
	if snap.OTel.NodeMetricsOverdue = true; got.NodeMetricsOverdue || !infraSummary(snap).NodeMetricsOverdue {
		t.Error("各台节点上装了 Agent、一次都没送到：要带给页面")
	}
	snap.Nodes = nil
	if got = infraSummary(snap); got.TotalNodes != nil || got.OnlineNodes != nil {
		t.Errorf("不知道有几台：%+v", got.NodeUsage)
	}
}
