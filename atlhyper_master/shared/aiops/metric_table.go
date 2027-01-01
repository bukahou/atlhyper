// metric_table.go 每项指标的说明，一项一行：加一项指标只在这里登记。各样写的是什么、不写按什么算，见 metricSpec

package aiops

import "AtlHyper/model/cluster"

var metricSpecs = map[string]metricSpec{
	// 服务
	MetricAPMErrorRate:         {source: SourceAPMServices, signal: SignalAPMErrors, label: "错误率"},
	MetricAPMP99Latency:        {source: SourceAPMServices, signal: SignalAPMLatency, label: "P99 延迟（毫秒）"},
	MetricAPMRequests:          {source: SourceAPMServices, signal: SignalRequestVolume, label: "每秒请求数"},
	MetricAPMHighErrorRate:     {source: SourceAPMServices, signal: SignalAPMErrors, category: "APM 高错误率"},
	MetricAPMHighP99Latency:    {source: SourceAPMServices, signal: SignalAPMLatency, category: "APM 高延迟"},
	MetricSustainedErrorRate:   {source: SourceAPMServices, signal: SignalAPMErrors, category: "错误率比平时高很多"},
	MetricSustainedLatency:     {source: SourceAPMServices, signal: SignalAPMLatency, category: "比平时慢很多"},
	MetricSustainedRequestDrop: {source: SourceAPMServices, signal: SignalRequestDrop, category: "请求比平时少很多"},
	MetricSustainedErrorLogs:   {source: SourceLogs, signal: SignalLogErrors, category: "错误日志比平时多很多"},
	MetricRuntimeGoroutines:    {source: SourceRuntime, signal: SignalRuntime, label: "协程数"},
	MetricRuntimeHeapBytes:     {source: SourceRuntime, signal: SignalRuntime, label: "堆内存（字节）"},
	MetricDBPoolSaturated:      {source: SourceRuntime, signal: SignalRuntime, label: "数据库连接池占满"},

	// 日志（条数在服务与整个集群上都算）
	"log_error_count":   {source: SourceLogs, signal: SignalLogErrors, label: "错误日志条数"},
	"log_warn_count":    {source: SourceLogs, signal: SignalOther, label: "警告日志条数"},
	MetricLogErrorSpike: {source: SourceLogs, signal: SignalLogErrors, category: "日志错误尖峰"},

	// Pod 与工作负载
	"restart_count":          {source: cluster.StaleKindPods, signal: SignalRestarts, label: "重启次数"},
	"max_container_restarts": {source: cluster.StaleKindPods, signal: SignalRestarts, label: "容器重启次数（最多的那个容器）"},
	"is_running":             {source: cluster.StaleKindPods, signal: SignalNotReady, label: "是否在运行"},
	"not_ready_containers":   {source: cluster.StaleKindPods, signal: SignalNotReady, label: "没就绪的容器数"},
	"container_anomaly":      {source: cluster.StaleKindPods, signal: SignalContainerCrash, category: "容器异常"},
	"critical_event":         {source: cluster.StaleKindEvents, signal: SignalK8sEvent, category: "K8s 事件"},
	"deployment_impact":      {source: cluster.StaleKindPods, signal: SignalWorkloadUnavailable, category: "工作负载影响"},
	MetricNoPods:             {source: cluster.StaleKindPods, signal: SignalWorkloadUnavailable, category: "工作负载影响"},
	MetricRolloutStuck:       {source: cluster.StaleKindDeployments, signal: SignalRolloutStuck, category: "发布卡住"},
	MetricMemoryFilling:      {source: cluster.StaleKindPods, signal: SignalMemoryFilling, category: "内存快到上限"},
	"job_failed":             {source: cluster.StaleKindJobs, signal: SignalJobFailed, category: "Job 失败"},

	// 节点
	"cpu_usage":       {source: cluster.StaleKindNodes, signal: SignalResource, label: "CPU 使用率"},
	"memory_usage":    {source: cluster.StaleKindNodes, signal: SignalResource, label: "内存使用率"},
	"disk_usage":      {source: SourceNodeMetrics, signal: SignalResource, label: "磁盘使用率"},
	"psi_cpu":         {source: SourceNodeMetrics, signal: SignalResource, label: "CPU 压力（PSI）"},
	"psi_memory":      {source: SourceNodeMetrics, signal: SignalResource, label: "内存压力（PSI）"},
	"psi_io":          {source: SourceNodeMetrics, signal: SignalResource, label: "IO 压力（PSI）"},
	"memory_pressure": {source: cluster.StaleKindNodes, signal: SignalNodePressure, category: "节点压力"},
	"disk_pressure":   {source: cluster.StaleKindNodes, signal: SignalNodePressure, category: "节点压力"},
	"pid_pressure":    {source: cluster.StaleKindNodes, signal: SignalNodePressure, category: "节点压力"},
	MetricNodeDown:    {source: cluster.StaleKindNodes, signal: SignalNodeDown},

	// 入口
	"error_rate":   {source: SourceIngressSLO, signal: SignalAPMErrors, label: "入口错误率"},
	"avg_latency":  {source: SourceIngressSLO, signal: SignalAPMLatency, label: "入口平均延迟"},
	"request_rate": {signal: SignalOther, label: "入口请求量"},

	// 集群底层
	MetricPodNetwork: {signal: SignalPodNetwork},
	MetricDiskWrite:  {signal: SignalDiskSlow},
	MetricEtcd:       {signal: SignalEtcd},
	MetricDatastore:  {signal: SignalDatastore},
	MetricClusterDNS: {signal: SignalClusterDNS},
}
