package collectorconfig

import (
	"errors"
	"net/url"
	"strings"
	"time"
)

// AgentParams 每台机器上的那一个采集器：抓本机的 node-exporter 与 kubelet、读本机容器的标准输出，推给 Station。
// 这三样至少有一样；除了写明可以空着的，其余都要给
type AgentParams struct {
	// NodeName 这台机器的名字，在 K8s 里是节点名。查询按它认是哪台机器
	NodeName     string
	NodeExporter NodeExporterParams
	Kubelet      KubeletParams
	Logs         LogParams
	Pod          PodParams
	// StationURL Station 收数据的地址：http://主机:端口，OTLP/HTTP 的端口（一般是 4318）
	StationURL string
	// Buffer Station 收不了的时候，节点指标与 kubelet 的用量最多攒多久，攒在内存里；超过之后新抓到的丢掉。
	// 容器日志不在此列：它停在文件里等，见 sendLogsToStation
	Buffer time.Duration
	Memory MemoryParams
	// 采集器自己听的两个地址（主机:端口）。它用宿主机的网络：只听本机，端口不能和机器上别的程序撞
	HealthAddress  string // 健康检查
	MetricsAddress string // 自身的指标：抓了多少、送了多少、丢了多少
}

// NodeExporterParams 去哪抓。两项都空着 = 没有可抓的，只收日志
type NodeExporterParams struct {
	Address string // 主机:端口
	// Container node-exporter 是这个 Pod 里的哪个容器；用机器上已有的那一个时空着
	Container string
}

// KubeletParams 去哪抓本机的 kubelet：Pod、容器、存储卷的用量。空着 = 不抓，生成的配置里没有任何与它有关的东西。
// 要给采集器一个能读 nodes/stats 与 nodes/metrics 的账号
type KubeletParams struct {
	Address string // 主机:端口，主机要是这台机器自己的地址
}

// LogParams 收哪些容器的标准输出
type LogParams struct {
	// Namespaces 收哪几个命名空间的。空着 = 不收，生成的配置里没有任何与它有关的东西
	Namespaces []string
	// PositionDir 各个文件读到哪了记在这个目录里：要已经有、采集器写得进去，并且换一个 Pod 之后还在。
	// 不收时用不到
	PositionDir string
}

// PodParams 采集器自己所在的 Pod
type PodParams struct {
	Name, Namespace, UID string
}

// nodeScrapeInterval 多久抓一次。Station 攒批的间隔与它对齐，见 batchMetrics
const nodeScrapeInterval = 15 * time.Second

func (p AgentParams) Validate() error {
	var found problems
	if strings.TrimSpace(p.NodeName) == "" {
		found.add("没有给机器名")
	}
	switch {
	case p.NodeExporter.Address != "":
		found.check(checkAddress("node-exporter 的地址", p.NodeExporter.Address))
	case p.NodeExporter.Container != "":
		found.add("写了 node-exporter 是容器 %q，没有写去哪抓：要给它的地址；不抓的话两项都不写", p.NodeExporter.Container)
	case p.Kubelet.Address == "" && len(p.Logs.Namespaces) == 0:
		found.add("没有可做的事：node-exporter 的地址、kubelet 的地址、收日志的命名空间至少给一样")
	}
	if p.Kubelet.Address != "" {
		found.check(checkAddress("kubelet 的地址", p.Kubelet.Address))
	}
	if p.Pod.Name == "" || p.Pod.Namespace == "" || p.Pod.UID == "" {
		found.add("采集器所在的 Pod 要给全：名字 %q、命名空间 %q、UID %q", p.Pod.Name, p.Pod.Namespace, p.Pod.UID)
	}
	found.check(p.Logs.check(p.Pod.Namespace))
	found.check(checkStationURL(p.StationURL))
	if p.Buffer < nodeScrapeInterval {
		found.add("Station 收不了时攒多久 %s 太短，至少是抓一次的间隔 %s", p.Buffer, nodeScrapeInterval)
	}
	found.check(p.Memory.check())
	found.check(checkAddress("健康检查的地址", p.HealthAddress))
	found.check(checkAddress("自身指标的地址", p.MetricsAddress))
	return found.join()
}

// checkStationURL 端口必须写明：不写就是 80，而 Station 不听 80。
// ⛔ 报错不带原文：里面可能有账号密码
func checkStationURL(raw string) error {
	u, err := url.Parse(raw)
	switch {
	case err != nil, u.Scheme != "http" && u.Scheme != "https", u.Hostname() == "":
		return errors.New("Station 的地址不对：要写成 http://主机:端口（OTLP/HTTP 的端口，一般是 4318）")
	case u.Port() == "":
		return errors.New("Station 的地址没有写端口：OTLP/HTTP 一般是 4318")
	case u.User != nil:
		return errors.New("Station 的地址里带了账号密码：生成的配置会写在磁盘上，不接受")
	}
	return nil
}
