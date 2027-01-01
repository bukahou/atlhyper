package collectorconfig

import (
	"net"
	"strconv"
	"time"
)

// layout 节点指标、kubelet 的用量、容器日志、应用送来的各有各的管道，给了哪样就有哪样，至少有一样；集群名由 Station 统一写
func (p AgentParams) layout() config {
	metricsHost, metricsPort := splitAddress(p.MetricsAddress)
	c := config{
		Receivers:  components{},
		Processors: components{},
		Exporters:  components{},
		Extensions: components{extensionHealth: listen{p.HealthAddress}},
		Service: service{
			Extensions: []string{extensionHealth},
			Pipelines:  map[string]pipeline{},
			Telemetry:  exposeSelf(metricsHost, metricsPort),
		},
	}
	var scrapes int // Station 收不了的这段时间里一共抓几次，每次是一批
	if p.NodeExporter.given() {
		addNodeMetrics(&c, p)
		scrapes += scrapesWithin(p.Buffer, nodeScrapeInterval)
	}
	if p.Kubelet.Address != "" {
		addOwnKubelet(&c, p)
		scrapes += kubeletScrapes(p.Buffer)
	}
	memory := p.memory()
	if scrapes > 0 {
		c.Processors[processorMemory] = limitMemory(memory.node)
		c.Exporters[exporterStation] = sendToStation(p.StationURL, scrapes)
	}
	if len(p.Logs.Namespaces) > 0 {
		c.Processors[processorMemoryLogs] = limitMemory(memory.logs)
		addContainerLogs(&c, p)
	}
	if p.Apps.given() {
		addApps(&c, p, memory)
	}
	return c
}

// receiverNodeMetrics 在进程里读这台机器，只有我们自己的 Agent 里有这个部件（atlhyper_agent/nodemetrics），官方的采集器不认识
const receiverNodeMetrics = "node_metrics"

// readNode 它的设置。读到的由它写成与抓 node_exporter（nodeExporterScrape）一样的样子
type readNode struct {
	Interval string        `json:"collection_interval"`
	Job      string        `json:"job"`
	NodeName string        `json:"node_name"`
	Paths    readNodePaths `json:"paths"`
	// SkipPrograms 不读每个程序用了多少
	SkipPrograms bool `json:"skip_programs,omitempty"`
	// Disks 盘的健康写在哪个文件
	Disks string `json:"disks,omitempty"`
}

type readNodePaths struct {
	Proc string `json:"proc"`
	Sys  string `json:"sys"`
	Root string `json:"root"`
}

// addNodeMetrics 读一次、抓一次都是一批，不用再攒
func addNodeMetrics(c *config, p AgentParams) {
	receiver := receiverPrometheus
	if files := p.NodeExporter.Files; files.given() {
		receiver = receiverNodeMetrics
		c.Receivers[receiver] = readNode{
			Interval: shortDuration(nodeScrapeInterval), Job: nodeExporterJob, NodeName: literal(p.NodeName),
			Paths:        readNodePaths{Proc: literal(files.Proc), Sys: literal(files.Sys), Root: literal(files.Root)},
			SkipPrograms: p.NodeExporter.SkipPrograms, Disks: p.NodeExporter.Disks,
		}
	} else {
		c.Receivers[receiver] = scrape(nodeExporterScrape(p.NodeExporter.Address, p.NodeName))
	}
	c.Processors[processorOwnPod] = stampOwnPod(p)
	c.Service.Pipelines["metrics"] = pipeline{
		Receivers:  []string{receiver},
		Processors: []string{processorMemory, processorOwnPod},
		Exporters:  []string{exporterStation},
	}
}

// splitAddress 拆开已经由 checkAddress 核对过的「主机:端口」
func splitAddress(address string) (host string, port int) {
	host, digits, _ := net.SplitHostPort(address)
	port, _ = strconv.Atoi(digits)
	return host, port
}

// stampOwnPod 写明数据来自哪个 Pod，Station 按 Pod 名补上其余的（工作负载、启动时间、镜像标签）。
//
// 不写的话这些属性全都没有：Station 对 Pod 靠的是数据自己带的 Pod 名或连接的来源地址，而用宿主机网络的 Pod
// 来源地址是机器的地址，对不上。采集器直接去抓 node-exporter 时这几个属性由 K8s 的服务发现给，键要和那时一样。
func stampOwnPod(p AgentParams) resourceProcessor {
	attributes := []attributeAction{
		insertAttribute("k8s.node.name", p.NodeName),
		insertAttribute("k8s.namespace.name", p.Pod.Namespace),
		insertAttribute("k8s.pod.name", p.Pod.Name),
		insertAttribute("k8s.pod.uid", p.Pod.UID),
	}
	if p.NodeExporter.Container != "" {
		attributes = append(attributes, insertAttribute("k8s.container.name", p.NodeExporter.Container)) // Station 按它找镜像标签
	}
	return resourceProcessor{Attributes: attributes}
}

// insertAttribute 数据里没有这个属性时写上，已经有的不盖
func insertAttribute(key, value string) attributeAction {
	return attributeAction{Key: key, Value: literal(value), Action: "insert"}
}

type otlpHTTPExporter struct {
	Endpoint string      `json:"endpoint"`
	Timeout  string      `json:"timeout"`
	Retry    retryPolicy `json:"retry_on_failure"`
	Queue    any         `json:"sending_queue"` // sendingQueue 或 noQueue
}

// sendToStation 节点指标与 kubelet 的用量用 OTLP/HTTP 推给 Station；batches 是最多排多少批。
//
//   - 不用 gRPC：它断线后自己决定多久再连，最长隔两分钟，采集器没有开放这个设置，Station 回来之后要多等这么久才接得上；
//     HTTP 每次重试都重新连，隔多久由这里定。
//   - 一直重试、不按时间放弃（max_elapsed_time 为 0）：攒多少由队列的长度管，排满之后新抓到的丢掉。
//   - 一路一路地送：接上之后几十批几秒就送完，先后也不乱。
func sendToStation(stationURL string, batches int) otlpHTTPExporter {
	return otlpHTTPExporter{
		Endpoint: literal(stationURL),
		Timeout:  "10s",
		Retry:    retryForever(),
		Queue:    sendingQueue{Size: batches, Consumers: 1},
	}
}

// retryForever 一直重试，最多隔 10 秒试一次
func retryForever() retryPolicy {
	return retryPolicy{Enabled: true, InitialInterval: "1s", MaxInterval: "10s", MaxElapsedTime: "0s"}
}

// scrapesWithin 这么长的时间里抓几次，不足一次的按一次算
func scrapesWithin(d, interval time.Duration) int {
	return int((d + interval - 1) / interval)
}
