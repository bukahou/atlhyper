// metric_table.go 每项指标的说明，一项一条：加一项指标只在这里登记。各样写的是什么、不写按什么算，见 metricSpec

package aiops

import "AtlHyper/model/cluster"

var metricSpecs = map[string]metricSpec{
	// 服务
	MetricAPMErrorRate: {
		source: SourceAPMServices, signal: SignalAPMErrors, label: "错误率", level: levelSpec{unit: UsualPercent, times: 100},
		sigmaFloor: fixedSigmaFloor(UsualErrorRateSigmaFloor), onlyHigherIsWorse: true,
		limit:   0.05, // 比率：5% 请求失败对用户已明显可感
		weights: metricWeights{"service": {0.15, ChannelStatistical}},
	},
	MetricAPMP99Latency: {
		source: SourceAPMServices, signal: SignalAPMLatency, label: "P99 延迟（毫秒）", level: levelSpec{unit: UsualP99Ms, times: 1},
		onlyHigherIsWorse: true,
		weights:           metricWeights{"service": {0.10, ChannelStatistical}},
	},
	MetricAPMRequests: {
		source: SourceAPMServices, signal: SignalRequestVolume, label: "每秒请求数", level: levelSpec{unit: UsualPerSecond, times: 1},
		weights: metricWeights{"service": {0.05, ChannelStatistical}},
	},
	MetricAPMHighErrorRate: {
		source: SourceAPMServices, signal: SignalAPMErrors, category: "APM 高错误率", level: levelSpec{unit: UsualPercent, times: 100, fixed: true},
		weights: metricWeights{"service": {0.20, ChannelDeterministic}},
	},
	MetricAPMHighP99Latency: {
		source: SourceAPMServices, signal: SignalAPMLatency, category: "APM 高延迟", level: levelSpec{unit: UsualP99Ms, times: 1, fixed: true},
		weights: metricWeights{"service": {0.15, ChannelDeterministic}},
	},
	MetricSustainedErrorRate:   {source: SourceAPMServices, signal: SignalAPMErrors, category: "错误率比平时高很多"},
	MetricSustainedLatency:     {source: SourceAPMServices, signal: SignalAPMLatency, category: "比平时慢很多"},
	MetricSustainedRequestDrop: {source: SourceAPMServices, signal: SignalRequestDrop, category: "请求比平时少很多"},
	MetricSustainedErrorLogs:   {source: SourceLogs, signal: SignalLogErrors, category: "错误日志比平时多很多"},
	MetricRuntimeGoroutines: {
		source: SourceRuntime, signal: SignalRuntime, label: "协程数",
		onlyHigherIsWorse: true,
		weights:           metricWeights{"service": {0.10, ChannelStatistical}},
	},
	MetricRuntimeHeapBytes: {
		source: SourceRuntime, signal: SignalRuntime, label: "堆内存（字节）",
		onlyHigherIsWorse: true,
		weights:           metricWeights{"service": {0.10, ChannelStatistical}},
	},
	MetricDBPoolSaturated: {
		source: SourceRuntime, signal: SignalRuntime, label: "数据库连接池占满",
		onlyHigherIsWorse: true, // 占满得久了会被学成平时，松开之后回到 0 不是坏事
		limit:             1,    // 个数：有一个连接池占满（在用到上限且有请求排队）就是异常，不看平时
		weights:           metricWeights{"service": {0.10, ChannelStatistical}},
	},

	// 日志：错误条数按服务、按整个集群各算一份
	"log_error_count": {
		source: SourceLogs, signal: SignalLogErrors, label: "错误日志条数", level: levelSpec{unit: UsualPer5Min, times: 1},
		sigmaFloor: countSigmaFloor, onlyHigherIsWorse: true,
		weights: metricWeights{"service": {0.05, ChannelStatistical}, "logs": {0.40, ChannelStatistical}},
	},
	"log_warn_count": {
		source: SourceLogs, signal: SignalOther, label: "警告日志条数",
		sigmaFloor: countSigmaFloor, onlyHigherIsWorse: true,
		weights: metricWeights{"logs": {0.20, ChannelStatistical}},
	},
	MetricLogErrorSpike: {
		source: SourceLogs, signal: SignalLogErrors, category: "日志错误尖峰", level: levelSpec{unit: UsualPer5Min, times: 1, fixed: true},
		weights: metricWeights{"logs": {0.40, ChannelDeterministic}},
	},

	// Pod 与工作负载
	"restart_count": {
		source: cluster.StaleKindPods, signal: SignalRestarts, label: "重启次数",
		sigmaFloor: noSigmaFloor,
		weights:    metricWeights{"pod": {0.20, ChannelBoth}},
	},
	"max_container_restarts": {
		source: cluster.StaleKindPods, signal: SignalRestarts, label: "容器重启次数（最多的那个容器）",
		sigmaFloor: noSigmaFloor,
		weights:    metricWeights{"pod": {0.10, ChannelBoth}},
	},
	"is_running": {
		source: cluster.StaleKindPods, signal: SignalNotReady, label: "是否在运行",
		weights: metricWeights{"pod": {0.10, ChannelBoth}},
	},
	"not_ready_containers": {
		source: cluster.StaleKindPods, signal: SignalNotReady, label: "没就绪的容器数",
		weights: metricWeights{"pod": {0.20, ChannelBoth}},
	},
	"container_anomaly": {
		source: cluster.StaleKindPods, signal: SignalContainerCrash, category: "容器异常",
		weights: metricWeights{"pod": {0.25, ChannelDeterministic}},
	},
	"critical_event": {
		source: cluster.StaleKindEvents, signal: SignalK8sEvent, category: "K8s 事件",
		weights: metricWeights{"pod": {0.15, ChannelDeterministic}},
	},
	"deployment_impact": {
		source: cluster.StaleKindPods, signal: SignalWorkloadUnavailable, category: "工作负载影响",
		weights: metricWeights{"pod": {0.25, ChannelDeterministic}},
	},
	MetricNoPods:        {source: cluster.StaleKindPods, signal: SignalWorkloadUnavailable, category: "工作负载影响"},
	MetricRolloutStuck:  {source: cluster.StaleKindDeployments, signal: SignalRolloutStuck, category: "发布卡住"},
	MetricMemoryFilling: {source: cluster.StaleKindPods, signal: SignalMemoryFilling, category: "内存快到上限"},
	"job_failed": {
		source: cluster.StaleKindJobs, signal: SignalJobFailed, category: "Job 失败",
		weights: metricWeights{"job": {0.30, ChannelDeterministic}, "cronjob": {0.30, ChannelDeterministic}}, // 失败的 Job 已被清理时落在定时任务上
	},

	// 节点：用量与等待时间都是百分数
	"cpu_usage": {
		source: cluster.StaleKindNodes, signal: SignalResource, label: "CPU 使用率",
		limit:   90, // 持续 90% 以上调度延迟已显著
		weights: metricWeights{"node": {0.20, ChannelStatistical}},
	},
	"memory_usage": {
		source: cluster.StaleKindNodes, signal: SignalResource, label: "内存使用率",
		limit:   90, // 逼近 OOM
		weights: metricWeights{"node": {0.20, ChannelStatistical}},
	},
	"disk_usage": {
		source: SourceNodeMetrics, signal: SignalResource, label: "磁盘使用率",
		limit:   90, // 留给运维的反应窗口
		weights: metricWeights{"node": {0.15, ChannelStatistical}},
	},
	"psi_cpu": {
		source: SourceNodeMetrics, signal: SignalResource, label: "CPU 压力（PSI）",
		limit:   50, // 一半时间在等 CPU
		weights: metricWeights{"node": {0.10, ChannelStatistical}},
	},
	"psi_memory": {
		source: SourceNodeMetrics, signal: SignalResource, label: "内存压力（PSI）",
		limit:   30, // 内存失速比 CPU 更早致命
		weights: metricWeights{"node": {0.10, ChannelStatistical}},
	},
	"psi_io": {
		source: SourceNodeMetrics, signal: SignalResource, label: "IO 压力（PSI）",
		limit:   50,
		weights: metricWeights{"node": {0.05, ChannelStatistical}},
	},
	"memory_pressure": {
		source: cluster.StaleKindNodes, signal: SignalNodePressure, category: "节点压力",
		weights: metricWeights{"node": {0.10, ChannelDeterministic}},
	},
	"disk_pressure": {
		source: cluster.StaleKindNodes, signal: SignalNodePressure, category: "节点压力",
		weights: metricWeights{"node": {0.05, ChannelDeterministic}},
	},
	"pid_pressure": {
		source: cluster.StaleKindNodes, signal: SignalNodePressure, category: "节点压力",
		weights: metricWeights{"node": {0.05, ChannelDeterministic}},
	},
	MetricNodeDown: {source: cluster.StaleKindNodes, signal: SignalNodeDown},

	// 入口
	"error_rate": {
		source: SourceIngressSLO, signal: SignalAPMErrors, label: "入口错误率", level: levelSpec{unit: UsualPercent, times: 1}, // 入口的错误率本来就是百分数
		sigmaFloor: fixedSigmaFloor(UsualIngressErrorRateSigmaFloor), onlyHigherIsWorse: true,
		weights: metricWeights{"ingress": {0.50, ChannelStatistical}},
	},
	"avg_latency": {
		source: SourceIngressSLO, signal: SignalAPMLatency, label: "入口平均延迟", level: levelSpec{unit: UsualAverageMs, times: 1},
		onlyHigherIsWorse: true,
		weights:           metricWeights{"ingress": {0.50, ChannelStatistical}},
	},
	"request_rate": {signal: SignalOther, label: "入口请求量"},

	// 集群底层
	MetricPodNetwork: {signal: SignalPodNetwork},
	MetricDiskWrite:  {signal: SignalDiskSlow},
	MetricEtcd:       {signal: SignalEtcd},
	MetricDatastore:  {signal: SignalDatastore},
	MetricClusterDNS: {signal: SignalClusterDNS},
}
