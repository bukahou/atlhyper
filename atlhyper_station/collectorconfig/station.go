package collectorconfig

// 组件的编号（「类型」或「类型/名字」）。管道按编号引用它们
const (
	receiverOTLP       = "otlp"
	receiverPrometheus = "prometheus"
	receiverKubelet    = "receiver_creator/kubeletstats" // Station 去各台机器抓
	receiverOwnKubelet = "kubeletstats"                  // 每台机器上的采集器只抓本机的

	receiverContainerLogs = "file_log/containers"

	processorMemory          = "memory_limiter"
	processorBatch           = "batch"
	processorBatchMetrics    = "batch/metrics"
	processorPodInfo         = "k8sattributes"
	processorResource        = "resource"
	processorKubelet         = "filter/kubeletstats"
	processorHealthSpans     = "filter/traces-health"
	processorRestoreInstance = "transform/restore_instance"
	processorIngress         = "transform/ingress_normalize"
	processorOwnPod          = "resource/pod"
	processorFromKubelet     = "resource/from_kubelet"
	processorKubeletAsIs     = "transform/kubelet_as_is"
	processorNode            = "resource/node"
	processorOldLogs         = "filter/old_logs"
	processorContainerLogs   = "transform/container_logs"

	exporterClickHouse = "clickhouse"
	exporterStation    = "otlp_http"

	exporterStationLogs = "otlp_http/logs"

	extensionHealth       = "health_check"
	extensionNodeObserver = "k8s_observer"
	extensionLogPositions = "file_storage/log_positions"
)

// layout 每条管道都先过内存上限；带 Pod 信息要在攒批之前（攒批之后没有连接，认不出是哪个 Pod 发来的）
func (p StationParams) layout() config {
	c := config{
		Receivers: components{receiverOTLP: receiveOTLP()},
		Processors: components{
			processorMemory:          limitMemory(p.Memory),
			processorBatch:           batchEvents(),
			processorBatchMetrics:    batchMetrics(),
			processorPodInfo:         attachPodInfo(),
			processorResource:        stampResource(p.ClusterName),
			processorHealthSpans:     dropHealthSpans(),
			processorRestoreInstance: restoreInstance(),
		},
		Exporters:  components{exporterClickHouse: storeInClickHouse(p.ClickHouse, p.Queue)},
		Extensions: components{extensionHealth: listen{"0.0.0.0:13133"}},
		Service: service{
			Extensions: []string{extensionHealth},
			Pipelines: map[string]pipeline{
				"traces": {
					Receivers:  []string{receiverOTLP},
					Processors: []string{processorMemory, processorPodInfo, processorResource, processorHealthSpans, processorBatch},
					Exporters:  []string{exporterClickHouse},
				},
				"logs": {
					Receivers:  []string{receiverOTLP},
					Processors: []string{processorMemory, processorPodInfo, processorResource, processorBatch},
					Exporters:  []string{exporterClickHouse},
				},
			},
			Telemetry: exposeSelf("0.0.0.0", 8888), // 不写时只听本机，Pod 外面看不到
		},
	}
	addMetrics(&c, p.Scrape)
	if p.Scrape.Kubelet {
		addKubeletUsage(&c)
		addKubeletVolumes(&c)
	}
	return c
}

// addMetrics 应用与各台机器上的采集器推来的指标，与按 opts 去抓的入口、丢包。
// 应用推来的按连接对上 Pod；抓来的没有连接、也不带 Pod 名，对不上就原样通过
func addMetrics(c *config, opts ScrapeParams) {
	receivers := []string{receiverOTLP}
	processors := []string{processorMemory, processorPodInfo, processorKubeletAsIs, processorRestoreInstance}
	var jobs []scrapeJob
	if opts.CiliumEnvoy {
		jobs = append(jobs, ciliumEnvoyJob())
		c.Processors[processorIngress] = normalizeIngress()
		processors = append(processors, processorIngress)
	}
	if opts.CiliumDrops {
		jobs = append(jobs, packetDropJob())
	}
	if len(jobs) > 0 {
		c.Receivers[receiverPrometheus] = scrape(jobs...)
		receivers = append(receivers, receiverPrometheus)
	}
	c.Processors[processorKubeletAsIs] = keepKubeletAsIs()
	c.Service.Pipelines["metrics"] = pipeline{
		Receivers:  receivers,
		Processors: append(processors, processorBatchMetrics, processorResource),
		Exporters:  []string{exporterClickHouse},
	}
}

// addKubeletUsage kubelet 的用量单独一条管道：不经 metrics 那条里给抓取来的指标用的转换，只写 ClickHouse
func addKubeletUsage(c *config) {
	c.Receivers[receiverKubelet] = kubeletUsage()
	c.Processors[processorKubelet] = keepKubeletUsage()
	c.Extensions[extensionNodeObserver] = nodeObserver{AuthType: authServiceAccount, ObserveNodes: true}
	c.Service.Extensions = append(c.Service.Extensions, extensionNodeObserver)
	c.Service.Pipelines["metrics/kubeletstats"] = pipeline{
		Receivers:  []string{receiverKubelet},
		Processors: []string{processorMemory, processorKubelet, processorBatchMetrics, processorResource},
		Exporters:  []string{exporterClickHouse},
	}
}

// nodeObserver 发现节点，给 kubeletUsage 用；不看 Pod
type nodeObserver struct {
	AuthType     string `json:"auth_type"`
	ObserveNodes bool   `json:"observe_nodes"`
	ObservePods  bool   `json:"observe_pods"`
}

// selfTelemetry 采集器自己的日志与指标
type selfTelemetry struct {
	Logs    selfLogs    `json:"logs"`
	Metrics selfMetrics `json:"metrics"`
}

type selfLogs struct {
	Level string `json:"level"`
}

type selfMetrics struct {
	Readers []selfReader `json:"readers"`
}

type selfReader struct {
	Pull selfPull `json:"pull"`
}

type selfPull struct {
	Exporter selfExporter `json:"exporter"`
}

type selfExporter struct {
	Prometheus selfPrometheus `json:"prometheus"`
}

type selfPrometheus struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

// exposeSelf 采集器自己的指标（收了多少、丢了多少、队列多长）摆在哪
func exposeSelf(host string, port int) selfTelemetry {
	return selfTelemetry{
		Logs:    selfLogs{Level: "info"},
		Metrics: selfMetrics{Readers: []selfReader{{Pull: selfPull{Exporter: selfExporter{Prometheus: selfPrometheus{Host: host, Port: port}}}}}},
	}
}
