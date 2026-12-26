// kubelet_catalog.go 是 Agent 依赖的 kubelet 用量（Pod、容器、存储卷）的指标与资源属性 —— 采集与查询两端的对齐点。
//
// 采集端：atlhyper_station/collectorconfig。Pod 与容器的来自官方的 kubeletstats 接收器（receiver_creator/kubeletstats +
// filter/kubeletstats，只放行这几个指标）；存储卷的来自 kubelet 自己的 /metrics，改成这里的名字再入库（kubelet_volumes.go）。
// 查询端：容量查询（capacity.go）与 Pod 曲线（metrics_pod.go）只认这里的常量；采集器那边改名时只改这一处。
// 自检：VerifyKubeletStatsCollected 核对 ClickHouse 里采到了没有。
package query

import (
	"slices"

	"AtlHyper/model_v3/metrics"
)

// 用到的 kubelet 用量（都是 gauge，进 otel_metrics_gauge），名字都照 kubeletstats 的写法
const (
	KubeletContainerCPU    = "container.cpu.usage"          // 核
	KubeletContainerMemory = "container.memory.working_set" // 字节
	KubeletVolumeAvailable = "k8s.volume.available"         // 字节
	KubeletVolumeCapacity  = "k8s.volume.capacity"          // 字节
	KubeletPodCPU          = "k8s.pod.cpu.usage"            // 核
	KubeletPodMemory       = "k8s.pod.memory.working_set"   // 字节
)

// KubeletStatsMetrics 本 Agent 查询的、由 kubeletstats 接收器给的指标全集
var KubeletStatsMetrics = []string{KubeletContainerCPU, KubeletContainerMemory, KubeletPodCPU, KubeletPodMemory}

// VolumeMetric 存储卷的一个指标：入库的名字，与它在 kubelet 自己的 /metrics 里的名字
type VolumeMetric struct{ Name, KubeletName string }

// KubeletVolumeMetrics 本 Agent 查询的存储卷指标全集；只有 PVC 的卷
var KubeletVolumeMetrics = []VolumeMetric{
	{KubeletVolumeAvailable, "kubelet_volume_stats_available_bytes"},
	{KubeletVolumeCapacity, "kubelet_volume_stats_capacity_bytes"},
}

// kubeletUsageNames 上面两份在库里的全部名字
func kubeletUsageNames() []string {
	names := slices.Clone(KubeletStatsMetrics)
	for _, metric := range KubeletVolumeMetrics {
		names = append(names, metric.Name)
	}
	return names
}

// podMetricNames Pod 曲线的统一名 → 采集器写的原名
var podMetricNames = map[string]string{
	metrics.PodMetricCPU:    KubeletPodCPU,
	metrics.PodMetricMemory: KubeletPodMemory,
}

// kubelet 用量的资源属性。存储卷的只有命名空间与 PVC，不说挂在哪个 Pod 上
const (
	KubeletAttrNamespace = "k8s.namespace.name"
	kubeletAttrPod       = "k8s.pod.name"
	kubeletAttrContainer = "k8s.container.name"
	KubeletAttrPVC       = "k8s.persistentvolumeclaim.name"
)
