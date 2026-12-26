// kubelet_catalog.go 是 Agent 依赖的 kubelet 用量（Pod、容器、存储卷、容器被限流）的指标与资源属性 —— 采集与查询两端的对齐点。
//
// 采集端：atlhyper_station/collectorconfig，由每台节点上的 Agent 采本机的（own_kubelet.go）。Pod 与容器的来自官方的 kubeletstats
// 接收器，只放行这几个指标（filter/kubeletstats）；存储卷与限流的来自 kubelet 自己的 /metrics 与 /metrics/cadvisor，
// 改成这里的名字再入库（kubelet_volumes.go、kubelet_throttling.go）。
// 查询端：容量查询（capacity.go）、Pod 曲线（metrics_pod.go）与限流（container_throttling.go）只认这里的常量；采集器那边改名时只改这一处。
// 自检：VerifyKubeletStatsCollected（kubelet_contract.go）核对 ClickHouse 里采到了没有。
package query

import "AtlHyper/model_v3/metrics"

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

// 容器被限流：累计值，进 otel_metrics_sum，名字与单位照官方采集容器的 docker_stats 接收器。
// K8s 按 100 毫秒一段给 CPU：一段里用完了上限那一份，剩下的时间就停着等下一段。没有设 CPU 上限的容器没有这三个，也不会被限
const (
	KubeletThrottlePeriods  = "container.cpu.throttling_data.periods"           // 一共过了几段（容器闲着的不数）
	KubeletThrottledPeriods = "container.cpu.throttling_data.throttled_periods" // 其中几段被限过
	KubeletThrottledTime    = "container.cpu.throttling_data.throttled_time"    // 一共停了多久，纳秒；几个线程一起停着时各算各的
)

// RenamedMetric kubelet 自己的 /metrics 里的一个指标：入库的名字，与它在那里的名字
type RenamedMetric struct{ Name, KubeletName string }

// KubeletThrottlingMetrics 容器被限流的指标全集，来自 kubelet 的 /metrics/cadvisor
var KubeletThrottlingMetrics = []RenamedMetric{
	{KubeletThrottlePeriods, "container_cpu_cfs_periods_total"},
	{KubeletThrottledPeriods, "container_cpu_cfs_throttled_periods_total"},
	{KubeletThrottledTime, "container_cpu_cfs_throttled_seconds_total"},
}

// KubeletVolumeMetrics 本 Agent 查询的存储卷指标全集；只有 PVC 的卷
var KubeletVolumeMetrics = []RenamedMetric{
	{KubeletVolumeAvailable, "kubelet_volume_stats_available_bytes"},
	{KubeletVolumeCapacity, "kubelet_volume_stats_capacity_bytes"},
}

// volumeMetricNames 存储卷指标在库里的名字
func volumeMetricNames() (names []string) {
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
	KubeletAttrPod       = "k8s.pod.name"
	KubeletAttrContainer = "k8s.container.name"
	KubeletAttrPVC       = "k8s.persistentvolumeclaim.name"
)

// KubeletAttrContainerID 数据点上的属性：容器这一次运行的编号，只有被限流的那三个有。容器重启后从 0 重新数，换了编号才分得开两次
const KubeletAttrContainerID = "container.id"
