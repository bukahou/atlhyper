package platformcheck

import (
	"bufio"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"AtlHyper/model_v3/cluster"
)

// inputs 一轮检查要用的东西，全部从最近一份快照里取好；取完不再改
type inputs struct {
	at       time.Time // 什么时候取的
	fromNode string
	nodes    []nodeTarget
	pods     map[string][]podTarget // 节点 → 能当目标的 Pod

	apiServers     []endpointTarget
	apiServersSkip string

	dns     []endpointTarget
	dnsName string // 问哪个名字（完整的、以点结尾）
	dnsSkip string
}

type nodeTarget struct{ name, ip string }

// endpointTarget 一个 API server 或一个 DNS 地址
type endpointTarget struct {
	kind, namespace, name, node, address string
}

func (t endpointTarget) key() string {
	return t.kind + "\x00" + t.namespace + "\x00" + t.name + "\x00" + t.address
}

func inputsOf(snap *cluster.ClusterSnapshot, options Options) *inputs {
	in := &inputs{pods: podTargets(snap)}
	nodeOfIP := map[string]string{}
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		in.nodes = append(in.nodes, nodeTarget{name: n.Summary.Name, ip: n.Addresses.InternalIP})
		for _, a := range n.Addresses.All {
			nodeOfIP[a.Address] = n.Summary.Name
		}
		nodeOfIP[n.Addresses.InternalIP] = n.Summary.Name
	}
	if options.PodName != "" {
		for i := range snap.Pods {
			if p := &snap.Pods[i].Summary; p.Name == options.PodName && p.Namespace == options.PodNamespace {
				in.fromNode = p.NodeName
			}
		}
	}
	in.apiServers, in.apiServersSkip = apiServerTargets(snap, nodeOfIP)
	in.dns, in.dnsName, in.dnsSkip = dnsTargets(snap, options.Resolver)
	return in
}

// apiServerTargets default/kubernetes 这个 Service 的每个端点（一个一个问：走负载均衡会被好的那台盖住）
func apiServerTargets(snap *cluster.ClusterSnapshot, nodeOfIP map[string]string) ([]endpointTarget, string) {
	svc := findService(snap, func(s *cluster.Service) bool {
		return s.Summary.Namespace == "default" && s.Summary.Name == "kubernetes"
	})
	if svc == nil || svc.Backends == nil || len(svc.Backends.Endpoints) == 0 {
		return nil, cluster.PlatformSkipNoEndpoints
	}
	port := backendPort(svc.Backends, "TCP")
	if port == 0 {
		return nil, cluster.PlatformSkipNoEndpoints
	}
	var out []endpointTarget
	for _, ep := range svc.Backends.Endpoints {
		node := nodeOfIP[ep.Address]
		out = append(out, endpointTarget{kind: cluster.EndpointAPIServer, name: node, node: node, address: join(ep.Address, port)})
	}
	return out, ""
}

// dnsTargets 集群 DNS 的每个就绪的 Pod，与它的 Service 地址。
// 先按容器里写的 DNS 地址认是哪个 Service，认不出再找 kube-system/kube-dns
func dnsTargets(snap *cluster.ClusterSnapshot, resolver Resolver) ([]endpointTarget, string, string) {
	if resolver.ClusterDomain == "" {
		return nil, "", cluster.PlatformSkipNoClusterDomain
	}
	svc := findService(snap, func(s *cluster.Service) bool {
		return s.Summary.ClusterIP != "" && slices.Contains(resolver.Servers, s.Summary.ClusterIP)
	})
	if svc == nil {
		svc = findService(snap, func(s *cluster.Service) bool {
			return s.Summary.Namespace == "kube-system" && s.Summary.Name == "kube-dns"
		})
	}
	if svc == nil {
		return nil, "", cluster.PlatformSkipNoEndpoints
	}
	var out []endpointTarget
	if b := svc.Backends; b != nil {
		port := backendPort(b, "UDP")
		for _, ep := range b.Endpoints {
			if !ep.Ready || ep.TargetRef == nil || port == 0 {
				continue
			}
			out = append(out, endpointTarget{kind: cluster.EndpointDNSPod, namespace: ep.TargetRef.Namespace, name: ep.TargetRef.Name, node: ep.NodeName, address: join(ep.Address, port)})
		}
	}
	if ip := svc.Summary.ClusterIP; ip != "" && ip != "None" {
		for _, p := range svc.Ports {
			if p.Protocol == "UDP" {
				out = append(out, endpointTarget{kind: cluster.EndpointDNSService, namespace: svc.Summary.Namespace, name: svc.Summary.Name, address: join(ip, p.Port)})
				break
			}
		}
	}
	if len(out) == 0 {
		return nil, "", cluster.PlatformSkipNoEndpoints
	}
	return out, "kubernetes.default.svc." + resolver.ClusterDomain + ".", ""
}

func findService(snap *cluster.ClusterSnapshot, match func(*cluster.Service) bool) *cluster.Service {
	for i := range snap.Services {
		if match(&snap.Services[i]) {
			return &snap.Services[i]
		}
	}
	return nil
}

// backendPort 端点里第一个这种协议的端口
func backendPort(b *cluster.ServiceBackends, protocol string) int32 {
	for _, p := range b.Ports {
		if p.Protocol == protocol {
			return p.Port
		}
	}
	return 0
}

func join(ip string, port int32) string { return net.JoinHostPort(ip, strconv.Itoa(int(port))) }

// Resolver 容器的 DNS 设置
type Resolver struct {
	// ClusterDomain 集群域名（如 cluster.local）；认不出为空
	ClusterDomain string
	Servers       []string
}

// ReadResolver 读容器的 /etc/resolv.conf；读不到时为空（DNS 那一项按不知道报）
func ReadResolver(path string) Resolver {
	f, err := os.Open(path)
	if err != nil {
		log.Warn("读不到 DNS 设置，不查集群 DNS", "path", path, "err", err)
		return Resolver{}
	}
	defer f.Close()
	return parseResolver(f)
}

// parseResolver 集群域名取自搜索域里 K8s 给 Pod 写的那一项「svc.<集群域名>」
func parseResolver(r io.Reader) Resolver {
	var out Resolver
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "nameserver":
			out.Servers = append(out.Servers, fields[1])
		case "search":
			for _, domain := range fields[1:] {
				if rest, ok := strings.CutPrefix(strings.TrimSuffix(domain, "."), "svc."); ok && rest != "" {
					out.ClusterDomain = rest
				}
			}
		}
	}
	return out
}
