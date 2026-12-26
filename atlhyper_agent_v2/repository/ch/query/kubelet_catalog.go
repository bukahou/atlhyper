// kubelet_catalog.go 是 Agent 依赖的 kubeletstats 指标与资源属性 —— 采集与查询两端的对齐点。
//
// 采集端：atlhyper_station/collectorconfig 生成的 receiver_creator/kubeletstats + filter/kubeletstats（只放行这几个指标、存储卷只留 PVC）。
// 查询端：容量查询（capacity.go）与 Pod 曲线（metrics_pod.go）只认这里的常量；采集器那边改名时只改这一处。
// 自检：VerifyKubeletStatsCollected 核对 ClickHouse 里采到了没有。
package query

import "AtlHyper/model_v3/metrics"

// 用到的 kubeletstats 指标（都是 gauge，进 otel_metrics_gauge）
const (
	KubeletContainerCPU    = "container.cpu.usage"          // 核
	KubeletContainerMemory = "container.memory.working_set" // 字节
	KubeletVolumeAvailable = "k8s.volume.available"         // 字节
	KubeletVolumeCapacity  = "k8s.volume.capacity"          // 字节
	KubeletPodCPU          = "k8s.pod.cpu.usage"            // 核
	KubeletPodMemory       = "k8s.pod.memory.working_set"   // 字节
)

// KubeletStatsMetrics 本 Agent 查询的 kubeletstats 指标全集
var KubeletStatsMetrics = []string{KubeletContainerCPU, KubeletContainerMemory, KubeletVolumeAvailable, KubeletVolumeCapacity, KubeletPodCPU, KubeletPodMemory}

// podMetricNames Pod 曲线的统一名 → 采集器写的原名
var podMetricNames = map[string]string{
	metrics.PodMetricCPU:    KubeletPodCPU,
	metrics.PodMetricMemory: KubeletPodMemory,
}

// kubeletstats 的资源属性
const (
	kubeletAttrNamespace = "k8s.namespace.name"
	kubeletAttrPod       = "k8s.pod.name"
	kubeletAttrContainer = "k8s.container.name"
	kubeletAttrPVC       = "k8s.persistentvolumeclaim.name"
)
