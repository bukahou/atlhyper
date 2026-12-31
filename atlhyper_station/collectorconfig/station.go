package collectorconfig

// 组件的编号（「类型」或「类型/名字」）。管道按编号引用它们
const (
	receiverOTLP       = "otlp"
	receiverPrometheus = "prometheus"
	receiverKubelet    = "receiver_creator/kubeletstats" // Station 去各台机器抓
	receiverOwnKubelet = "kubeletstats"                  // 每台机器上的采集器只抓本机的

	receiverContainerLogs = "file_log/containers"

	processorMemory          = "memory_limiter"
	processorMemoryLogs      = "memory_limiter/logs"
	processorPodInfo         = "k8s_attributes"
	processorResource        = "resource"
	processorUnwritable      = "filter/unwritable"
	processorKubelet         = "filter/kubeletstats"
	processorHealthSpans     = "filter/traces-health"
	processorRestoreInstance = "transform/restore_instance"
	processorOwnPod          = "resource/pod"
	processorFromKubelet     = "resource/from_kubelet"
	processorKubeletAsIs     = "transform/kubelet_as_is"
	processorNode            = "resource/node"
	processorOldLogs         = "filter/old_logs"
	processorContainerLogs   = "transform/container_logs"

	exporterClickHouse        = "clickhouse"
	exporterClickHouseMetrics = "clickhouse/metrics"
	exporterStation           = "otlp_http"

	exporterStationLogs = "otlp_http/logs"

	extensionHealth       = "health_check"
	extensionNodeObserver = "k8s_observer"
	extensionLogPositions = "file_storage/log_positions"
)

// layout 每条管道都先过内存上限；攒批在导出那一步（见 storeInClickHouse）
func (p StationParams) layout() config {
	c := config{
		Receivers: components{receiverOTLP: receiveOTLP()},
		Processors: components{
			processorMemory:          limitMemory(p.Memory),
			processorBeforePodInfo:   rememberOwnPlace(),
			processorPodInfo:         attachPodInfo(),
			processorAfterPodInfo:    dropForwarderPlace(),
			processorResource:        stampResource(p.ClusterName),
			processorHealthSpans:     dropHealthSpans(),
			processorUnwritable:      dropUnwritable(p.ClickHouse.Retention),
			processorRestoreInstance: restoreInstance(),
		},
		Exporters: components{
			exporterClickHouse:        storeEvents(p, p.Queue),
			exporterClickHouseMetrics: storeMetrics(p, p.Queue),
		},
		Extensions: components{extensionHealth: listen{"0.0.0.0:13133"}},
		Service: service{
			Extensions: []string{extensionHealth},
			Pipelines: map[string]pipeline{
				"traces": {
					Receivers:  []string{receiverOTLP},
					Processors: []string{processorMemory, processorUnwritable, processorBeforePodInfo, processorPodInfo, processorAfterPodInfo, processorResource, processorHealthSpans},
					Exporters:  []string{exporterClickHouse},
				},
				"logs": {
					Receivers:  []string{receiverOTLP},
					Processors: []string{processorMemory, processorUnwritable, processorBeforePodInfo, processorPodInfo, processorAfterPodInfo, processorResource},
					Exporters:  []string{exporterClickHouse},
				},
			},
			Telemetry: exposeSelf("0.0.0.0", selfMetricsPort), // 不写时只听本机，Pod 外面看不到
		},
	}
	addMetrics(&c, p.Scrape)
	if kinds := ingressKinds(p.Scrape); len(kinds) > 0 {
		addIngress(&c, kinds)
	}
	addSelf(&c, selfMetricsPort)
	addMachines(&c, p)
	addMachineApps(&c, p)
	if p.Scrape.Kubelet {
		addKubeletUsage(&c)
		addKubeletVolumes(&c)
	}
	if p.Scrape.Middleware {
		if p.InMemory { // 编在程序里的那一个另起一份只管中间件，见 MiddlewareParams
			c.shareWith(middlewareShare, p.Queue)
		} else {
			addMiddleware(&c, p.Accounts, exporterClickHouseMetrics)
		}
	}
	return c
}

// addMetrics 应用与各台机器上的采集器推来的指标，与按 opts 去抓的丢包（入口另走一条，见 addIngress）。
// 应用推来的按连接对上 Pod；抓来的没有连接、也不带 Pod 名，对不上就原样通过
func addMetrics(c *config, opts ScrapeParams) {
	receivers := []string{receiverOTLP}
	processors := []string{processorMemory, processorUnwritable, processorBeforePodInfo, processorPodInfo, processorAfterPodInfo, processorKubeletAsIs, processorRestoreInstance}
	if opts.CiliumDrops {
		c.Receivers[receiverPrometheus] = scrape(packetDropJob())
		receivers = append(receivers, receiverPrometheus)
	}
	c.Processors[processorKubeletAsIs] = keepKubeletAsIs()
	c.Service.Pipelines["metrics"] = pipeline{
		Receivers:  receivers,
		Processors: append(processors, processorResource),
		Exporters:  []string{exporterClickHouseMetrics},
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
		Processors: []string{processorMemory, processorKubelet, processorResource},
		Exporters:  []string{exporterClickHouseMetrics},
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
	// 名字照采集器自己的，不加 _total 之类的后缀与说明来自哪个部件的标签。要写明：不写时各版本的默认不一样（0.152.0 改过）
	WithoutScopeInfo  bool `json:"without_scope_info"`
	WithoutTypeSuffix bool `json:"without_type_suffix"`
	WithoutUnits      bool `json:"without_units"`
}

// exposeSelf 采集器自己的指标（收了多少、丢了多少、队列多长）摆在哪
func exposeSelf(host string, port int) selfTelemetry {
	prometheus := selfPrometheus{Host: host, Port: port, WithoutScopeInfo: true, WithoutTypeSuffix: true, WithoutUnits: true}
	return selfTelemetry{
		Logs:    selfLogs{Level: "info"},
		Metrics: selfMetrics{Readers: []selfReader{{Pull: selfPull{Exporter: selfExporter{Prometheus: prometheus}}}}},
	}
}
