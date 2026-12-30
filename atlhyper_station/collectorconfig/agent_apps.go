package collectorconfig

// 本节点上的应用把链路、日志、指标先交给 Agent，由它转给 Station：Station 重启、换版的那一会儿由它攒着，应用不用管。
//
// 只收本节点来的，是谁送来的写在每份资源上，见 atlhyper_agent/podintake；Station 照着认 Pod，见 forwarded.go。
// 与节点指标、容器日志各走各的管道，各有各的内存线：应用的最先不收，见 agentMemory。

const (
	receiverApps        = "pod_intake" // 只有我们自己的 Agent 里有
	processorMemoryApps = "memory_limiter/apps"
	exporterStationApps = "otlp_http/apps"
	extensionLimit      = "intake_limit" // 同上，见 atlhyper_agent/embedded/intakelimit
)

const (
	// appRequests 同一刻最多收几个请求。平常的一个一毫秒上下就收完，满了的等一等或晚点再送
	appRequests = 4

	// appQueueMiB Station 收不了时，链路、日志、指标各最多攒多少（按送的时候的大小算）。要装得下最大的一个请求，不然它永远送不出去。
	// 内存里要占好几倍，多半先到内存那条线
	appQueueMiB = 24

	// appSenders 同时往 Station 送几个。Station 停过一阵之后，攒着的要与新来的一起补上
	appSenders = 4
)

// AppParams 收不收本节点上的应用送来的，听在哪两个地址（主机:端口）。都空着 = 不收，应用直接送 Station
type AppParams struct {
	GRPC, HTTP string
}

func (p AppParams) given() bool { return p != AppParams{} }

func (p AppParams) check() error {
	if !p.given() {
		return nil
	}
	var found problems
	found.check(checkAddress("收应用数据的 gRPC 的地址", p.GRPC))
	found.check(checkAddress("收应用数据的 HTTP 的地址", p.HTTP))
	if p.GRPC == p.HTTP {
		found.add("收应用数据的两个地址不能一样：%s", p.GRPC)
	}
	return found.join()
}

type podIntake struct {
	GRPC  string `json:"grpc"`
	HTTP  string `json:"http"`
	Limit string `json:"limit"`
}

type intakeLimit struct {
	MaxRequests    int `json:"max_requests"`
	RefuseAboveMiB int `json:"refuse_above_mib"`
	CeilingMiB     int `json:"ceiling_mib"`
}

// refusesFrom 从用到多少起不收新的
func (p MemoryParams) refusesFrom() int { return p.LimitMiB - p.SpikeLimitMiB }

// addApps 收下就算 Agent 的了，所以排队在回「收下了」之前：排不进去当场说没收，发送方会再送。
// ⛔ 中间不攒批：攒批的那一步先回「收下了」，后面排不进去就丢了。收到几个就送几个，也不会合成一个大得 Station 不收的
func addApps(c *config, p AgentParams, memory agentMemory) {
	c.Receivers[receiverApps] = podIntake{GRPC: literal(p.Apps.GRPC), HTTP: literal(p.Apps.HTTP), Limit: extensionLimit}
	// 内存过了应用那条线时，在口上就不收：等 memory_limiter 来拒绝的话，正文已经读进来、解开了，几 MiB 的一个解开要占几十 MiB。
	// 没有过线、但再收一个会顶到机器自己的指标那条线的，也不收
	c.Extensions[extensionLimit] = intakeLimit{MaxRequests: appRequests, RefuseAboveMiB: memory.apps.refusesFrom(), CeilingMiB: memory.node.refusesFrom()}
	c.Service.Extensions = append(c.Service.Extensions, extensionLimit)
	limiter := limitMemory(memory.apps)
	limiter.CheckInterval = "100ms" // 一秒能进来几百个
	c.Processors[processorMemoryApps] = limiter
	c.Exporters[exporterStationApps] = otlpHTTPExporter{
		Endpoint: literal(p.StationURL),
		Timeout:  "10s",
		Retry:    retryForever(),
		Queue:    sendingQueue{Sizer: "bytes", Size: appQueueMiB << 20, Consumers: appSenders},
	}
	for _, signal := range []string{"traces", "metrics", "logs"} {
		c.Service.Pipelines[signal+"/apps"] = pipeline{
			Receivers:  []string{receiverApps},
			Processors: []string{processorMemoryApps},
			Exporters:  []string{exporterStationApps},
		}
	}
}

// agentMemory 几样各用到多少就先不收新的。
//
// 采集器量的是整个进程用了多少，分不出是谁用的，所以按要紧的先后排：应用的最先停，它们会再送；然后是容器日志，它停在文件里等；
// 读机器、抓 kubelet 的最后，那一次没收下就没有了。只做一样的时候那一样用满
type agentMemory struct {
	node, logs, apps MemoryParams
}

func (p AgentParams) memory() agentMemory {
	m := agentMemory{node: p.Memory, logs: p.Memory, apps: p.Memory}
	if p.NodeExporter.given() || p.Kubelet.Address != "" {
		m.logs, m.apps = p.Memory.share(2, 3), p.Memory.share(2, 3)
	}
	if len(p.Logs.Namespaces) > 0 {
		m.apps = p.Memory.share(1, 2)
	}
	return m
}

// share 分成 of 份，取其中几份
func (p MemoryParams) share(parts, of int) MemoryParams {
	return MemoryParams{LimitMiB: p.LimitMiB * parts / of, SpikeLimitMiB: p.SpikeLimitMiB * parts / of}
}
