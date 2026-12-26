package collectorconfig

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
)

// 应用把链路、日志、指标发到这两个端口；K8s 的 Service 与各应用的环境变量都写着它们
const (
	otlpGRPCAddress = "0.0.0.0:4317"
	otlpHTTPAddress = "0.0.0.0:4318"
)

// authServiceAccount 用 Pod 自己的服务账号访问 K8s
const authServiceAccount = "serviceAccount"

type listen struct {
	Endpoint string `json:"endpoint"`
}

type otlpReceiver struct {
	Protocols otlpProtocols `json:"protocols"`
}

type otlpProtocols struct {
	GRPC listen `json:"grpc"`
	HTTP listen `json:"http"`
}

func receiveOTLP() otlpReceiver {
	return otlpReceiver{Protocols: otlpProtocols{GRPC: listen{otlpGRPCAddress}, HTTP: listen{otlpHTTPAddress}}}
}

// prometheusReceiver 主动去抓的指标。它这一段里的 $ 要写成 $$：采集器先把配置里的 $ 当成变量展开
type prometheusReceiver struct {
	Config prometheusConfig `json:"config"`
}

type prometheusConfig struct {
	ScrapeConfigs []scrapeJob `json:"scrape_configs"`
}

type scrapeJob struct {
	JobName  string `json:"job_name"`
	Interval string `json:"scrape_interval"`
	// 怎么抓：不写是 /metrics、http、不带凭证、要对方压缩
	Path              string               `json:"metrics_path,omitempty"`
	EnableCompression *bool                `json:"enable_compression,omitempty"`
	Scheme            string               `json:"scheme,omitempty"`
	Authorization     *scrapeAuthorization `json:"authorization,omitempty"`
	TLS               *scrapeTLS           `json:"tls_config,omitempty"`
	// 抓谁：从 K8s 里发现，或直接写死
	Discovery []k8sDiscovery `json:"kubernetes_sd_configs,omitempty"`
	Static    []staticTarget `json:"static_configs,omitempty"`
	// Relabel 抓之前：挑哪些目标、给目标带什么标签
	Relabel []relabelRule `json:"relabel_configs,omitempty"`
	// MetricRelabel 抓到之后：留哪些指标
	MetricRelabel []relabelRule `json:"metric_relabel_configs"`
}

// scrapeAuthorization 带上文件里的令牌（Bearer）
type scrapeAuthorization struct {
	CredentialsFile string `json:"credentials_file"`
}

type scrapeTLS struct {
	InsecureSkipVerify bool `json:"insecure_skip_verify"`
}

// k8sDiscovery 从 K8s 里发现哪一种对象；机器不分命名空间
type k8sDiscovery struct {
	Role       string           `json:"role"`
	Namespaces *namespaceFilter `json:"namespaces,omitempty"`
}

// staticTarget 写死的目标，与给它们带的标签
type staticTarget struct {
	Targets []string          `json:"targets"`
	Labels  map[string]string `json:"labels,omitempty"`
}

type namespaceFilter struct {
	Names []string `json:"names"`
}

type relabelRule struct {
	SourceLabels []string `json:"source_labels"`
	Regex        string   `json:"regex,omitempty"`
	TargetLabel  string   `json:"target_label,omitempty"`
	Replacement  string   `json:"replacement,omitempty"`
	Action       string   `json:"action,omitempty"`
}

// keepMatching 只留下标签（几个的按分号连起来）整个对得上 regex 的
func keepMatching(regex string, labels ...string) relabelRule {
	return relabelRule{SourceLabels: labels, Regex: regex, Action: "keep"}
}

// dropMatching 丢掉对得上的，写法同 keepMatching
func dropMatching(regex string, labels ...string) relabelRule {
	return relabelRule{SourceLabels: labels, Regex: regex, Action: "drop"}
}

// copyLabel 把 from 的值写进 to
func copyLabel(from, to string) relabelRule {
	return relabelRule{SourceLabels: []string{from}, TargetLabel: to}
}

// anyOf 写成规则里的「几个之一」
func anyOf(names []string) string { return strings.Join(names, "|") }

const (
	labelMetricName = "__name__"
	labelInstance   = "instance"
	labelAddress    = "__address__"
	labelPodApp     = "__meta_kubernetes_pod_label_k8s_app"
	labelPodIP      = "__meta_kubernetes_pod_ip"
	labelPodNode    = "__meta_kubernetes_pod_node_name"
	labelPodPort    = "__meta_kubernetes_pod_container_port_name"
)

// nodeExporterJob 节点指标的任务名。它会成为 service.name，Station 按它把机器名写进 net.host.name（见 restoreInstance）
const nodeExporterJob = "node-exporter"

// nodeExporterScrape 本机的 CPU、内存、磁盘、网卡、温度。
//
// 标签 instance 与 nodename 写成机器名：查询按它们认是哪台机器，写成抓取的地址就全是 127.0.0.1 了。
func nodeExporterScrape(address, nodeName string) scrapeJob {
	node := literal(nodeName)
	return scrapeJob{
		JobName:  nodeExporterJob,
		Interval: shortDuration(nodeScrapeInterval),
		Static:   []staticTarget{{Targets: []string{literal(address)}, Labels: map[string]string{labelInstance: node, "nodename": node}}},
		MetricRelabel: []relabelRule{
			// 容器的虚拟网卡：每个 Pod 一块，数量跟着 Pod 涨，节点的网络只看物理网卡
			dropMatching("node_network_.*;(lxc.*|cilium_.*|veth.*|docker.*|flannel.*|cali.*|tunl.*|vxlan.*|lo)", labelMetricName, "device"),
			// nbd 是空设备：内核模块一加载就是 16 个，每个都有全套磁盘指标
			dropMatching("node_disk_.*;nbd[0-9]+", labelMetricName, "device"),
			keepMatching(query.NodeExporterKeepRegex(), labelMetricName),
		},
	}
}

func podsIn(namespace string) []k8sDiscovery {
	return []k8sDiscovery{{Role: "pod", Namespaces: &namespaceFilter{Names: []string{namespace}}}}
}

func scrape(jobs ...scrapeJob) prometheusReceiver {
	return prometheusReceiver{Config: prometheusConfig{ScrapeConfigs: jobs}}
}

// ciliumNamespace Cilium 装在这里。这一个、单独跑成一组 Pod 的 Envoy（k8s-app=cilium-envoy）、它的指标端口 9964 都是 Cilium 的默认，
// 改过的集群抓不到，README 写明了
const ciliumNamespace = "kube-system"

// ciliumEnvoyJob 入口的请求数与耗时，来自 Cilium Gateway 底下的 Envoy。
//
// 与入口的实现有关的只有这里与 normalizeIngress：Agent 只认 ingress_* 这一组名字，换一种入口（Nginx、Traefik、
// Envoy Gateway）只改这两处。每台节点都有一个 Envoy，但只有拿着入口地址的那台有请求，其余的抓到的是零，合计时不影响。
func ciliumEnvoyJob() scrapeJob {
	return scrapeJob{
		JobName:   "cilium-envoy",
		Interval:  "15s",
		Discovery: podsIn(ciliumNamespace),
		Relabel: []relabelRule{
			keepMatching("cilium-envoy", labelPodApp),
			// 指标端口固定 9964，是 Cilium 内置的，Pod 的声明里没有
			{SourceLabels: []string{labelPodIP}, TargetLabel: labelAddress, Replacement: "$$1:9964"},
			copyLabel(labelPodNode, "node"),
		},
		MetricRelabel: []relabelRule{
			// 只留算 SLO 要的三类：按状态码分的请求数、耗时分布、超时
			keepMatching("envoy_cluster_upstream_rq_xx|envoy_cluster_upstream_rq_time_(bucket|count|sum)|envoy_cluster_upstream_rq_timeout", labelMetricName),
			// 只要 Gateway 的后端，写法见 normalizeIngress。不要 Envoy 自己的：管理面、取配置的连接、网络策略用的出口
			keepMatching("[^/]+/cilium-gateway-.*", "envoy_cluster_name"),
		},
	}
}

// packetDropJob 丢包：每台节点上 cilium 代理自己数的（Hubble），只留这一项。
// 任务名会成为 service.name，任务名、指标名与节点标签都由查询那一端给：两边对不上时丢包一栏静默空白
func packetDropJob() scrapeJob {
	job, metric, nodeLabel := query.PacketDropScrape()
	return scrapeJob{
		JobName:       job,
		Interval:      "60s",
		Discovery:     podsIn(ciliumNamespace),
		Relabel:       []relabelRule{keepMatching("cilium;hubble-metrics", labelPodApp, labelPodPort), copyLabel(labelPodNode, nodeLabel)},
		MetricRelabel: []relabelRule{keepMatching(metric, labelMetricName)},
	}
}

// receiverCreator 按发现到的对象各起一份接收器，新节点自动加上
type receiverCreator struct {
	WatchObservers []string                    `json:"watch_observers"`
	Receivers      map[string]receiverTemplate `json:"receivers"`
}

type receiverTemplate struct {
	Rule   string              `json:"rule"`
	Config kubeletStatsReceive `json:"config"`
}

type kubeletStatsReceive struct {
	AuthType           string   `json:"auth_type"`
	CollectionInterval string   `json:"collection_interval"`
	Endpoint           string   `json:"endpoint"`
	InsecureSkipVerify bool     `json:"insecure_skip_verify"`
	MetricGroups       []string `json:"metric_groups"`
}

// kubelet 的用量多久抓一次。存储卷的 kubelet 自己也是一分钟才算一遍
const (
	kubeletUsageInterval   = 30 * time.Second
	kubeletVolumesInterval = time.Minute
)

// kubeletStats Pod 与容器的 CPU、内存：向 endpoint 上的 kubelet 要。存储卷的用量见 kubeletVolumesJob。
//
//   - 不要 node 那一组：节点的读数由节点上的采集给。
//   - ⛔ 不加 extra_metadata_labels：它要多调 kubelet 的 /pods，在没有细粒度 kubelet 授权的版本上要 nodes/proxy，权限过大。
//   - 不核对 kubelet 的证书：一般是自签的，不由集群的 CA 签发。
func kubeletStats(endpoint string) kubeletStatsReceive {
	return kubeletStatsReceive{
		AuthType:           authServiceAccount,
		CollectionInterval: shortDuration(kubeletUsageInterval),
		Endpoint:           endpoint,
		InsecureSkipVerify: true,
		MetricGroups:       []string{"container", "pod"},
	}
}

// kubeletUsage 由 Station 去抓：只有一个采集器，所以用发现节点的办法给每台节点各起一份
func kubeletUsage() receiverCreator {
	return receiverCreator{
		WatchObservers: []string{extensionNodeObserver},
		Receivers: map[string]receiverTemplate{"kubeletstats": {
			Rule:   `type == "k8s.node"`,
			Config: kubeletStats("`endpoint`:`kubelet_endpoint_port`"), // 反引号里的由 receiver_creator 换成那台节点的
		}},
	}
}
