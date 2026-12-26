package collectorconfig

// 组件的编号（「类型」或「类型/名字」）。管道按编号引用它们
const (
	receiverOTLP       = "otlp"
	receiverPrometheus = "prometheus"
	receiverKubelet    = "receiver_creator/kubeletstats"

	processorMemory          = "memory_limiter"
	processorBatch           = "batch"
	processorBatchMetrics    = "batch/metrics"
	processorPodInfo         = "k8sattributes"
	processorResource        = "resource"
	processorKubelet         = "filter/kubeletstats"
	processorHealthSpans     = "filter/traces-health"
	processorRestoreInstance = "transform/restore_instance"
	processorIngress         = "transform/ingress_normalize"

	exporterDebug      = "debug"
	exporterPrometheus = "prometheus"
	exporterClickHouse = "clickhouse"

	extensionHealth       = "health_check"
	extensionNodeObserver = "k8s_observer"
)

// stationConfig 放在 ClickHouse 旁边的那一个采集器。
//
// 每条管道都先过内存上限；带 Pod 信息要在攒批之前（攒批之后没有连接，认不出是哪个 Pod 发来的）。
func stationConfig(p Params) config {
	return config{
		Receivers: components{
			receiverOTLP:       receiveOTLP(),
			receiverPrometheus: scrape(ciliumEnvoyJob(), packetDropJob()),
			receiverKubelet:    kubeletUsage(),
		},
		Processors: components{
			processorMemory:          limitMemory(p.Memory),
			processorBatch:           batchEvents(),
			processorBatchMetrics:    batchMetrics(),
			processorPodInfo:         attachPodInfo(),
			processorResource:        stampResource(p.ClusterName),
			processorKubelet:         keepKubeletUsage(),
			processorHealthSpans:     dropHealthSpans(),
			processorRestoreInstance: restoreInstance(),
			processorIngress:         normalizeIngress(),
		},
		Exporters: components{
			exporterDebug:      debugExporter{Verbosity: "basic"},
			exporterPrometheus: exposeMetrics(),
			exporterClickHouse: storeInClickHouse(p.ClickHouse, p.Queue),
		},
		Extensions: components{
			extensionHealth:       listen{"0.0.0.0:13133"},
			extensionNodeObserver: nodeObserver{AuthType: authServiceAccount, ObserveNodes: true},
		},
		Service: service{
			Extensions: []string{extensionHealth, extensionNodeObserver},
			Pipelines: map[string]pipeline{
				"traces": {
					Receivers:  []string{receiverOTLP},
					Processors: []string{processorMemory, processorPodInfo, processorResource, processorHealthSpans, processorBatch},
					Exporters:  []string{exporterClickHouse},
				},
				// 应用推来的指标按连接对上 Pod；抓来的没有连接、也不带 Pod 名，对不上就原样通过
				"metrics": {
					Receivers:  []string{receiverOTLP, receiverPrometheus},
					Processors: []string{processorMemory, processorPodInfo, processorRestoreInstance, processorIngress, processorBatchMetrics, processorResource},
					Exporters:  []string{exporterDebug, exporterPrometheus, exporterClickHouse},
				},
				// kubelet 的用量单独一条：不经上面那条里给抓取来的指标用的转换，只写 ClickHouse
				"metrics/kubeletstats": {
					Receivers:  []string{receiverKubelet},
					Processors: []string{processorMemory, processorKubelet, processorBatchMetrics, processorResource},
					Exporters:  []string{exporterClickHouse},
				},
				"logs": {
					Receivers:  []string{receiverOTLP},
					Processors: []string{processorMemory, processorPodInfo, processorResource, processorBatch},
					Exporters:  []string{exporterClickHouse},
				},
			},
			Telemetry: exposeSelf(),
		},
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

// exposeSelf 采集器自己的指标（收了多少、丢了多少、队列多长）摆在 8888。不写时只听本机，Pod 外面看不到
func exposeSelf() selfTelemetry {
	return selfTelemetry{
		Logs:    selfLogs{Level: "info"},
		Metrics: selfMetrics{Readers: []selfReader{{Pull: selfPull{Exporter: selfExporter{Prometheus: selfPrometheus{Host: "0.0.0.0", Port: 8888}}}}}},
	}
}
