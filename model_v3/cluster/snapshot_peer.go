package cluster

import (
	"net"
	"strings"
)

// snapshot_peer.go 调用一侧的段调的是哪个服务。
//
// 对端只看段上的结构化属性（apm.PeerOf 那几项）：被调方主机按 K8s Service 的 DNS 形态读出（命名空间、Service 名），
// 只认快照里真有的 Service；不为某个应用的命名习惯写特例，认不出就是认不出（不猜）。

// ServiceRef 一个 K8s Service（命名空间、名字）
type ServiceRef struct {
	Namespace, Name string
}

// k8sServiceLabel K8s Service 的 DNS 名里固定的那一节（<svc>.<ns>.svc.<集群域>）
const k8sServiceLabel = "svc"

// PeerHostCandidates 被调方主机按 K8s Service 的 DNS 形态可能指的 Service，按先后：
//
//	<svc>                          调用方所在的命名空间
//	<svc>.<ns>
//	<svc>.<ns>.svc[.<集群域>]
//	<pod>.<svc>.<ns>.svc[.<集群域>]  无头 Service 下某个 Pod 的名字
//
// 带端口、末尾带点、大小写不同都认（DNS 不分大小写）；IP 与空串没有候选；
// 三节及以上、又不带 svc 那一节的（如外部域名）没有候选
func PeerHostCandidates(host, callerNamespace string) []ServiceRef {
	host = strings.TrimSpace(host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" || net.ParseIP(host) != nil {
		return nil
	}
	labels := strings.Split(host, ".")
	for _, l := range labels {
		if l == "" {
			return nil
		}
	}
	var out []ServiceRef
	switch {
	case len(labels) == 1:
		if callerNamespace != "" {
			out = append(out, ServiceRef{Namespace: callerNamespace, Name: labels[0]})
		}
	case len(labels) == 2:
		out = append(out, ServiceRef{Namespace: labels[1], Name: labels[0]})
	default:
		if labels[2] == k8sServiceLabel {
			out = append(out, ServiceRef{Namespace: labels[1], Name: labels[0]})
		}
		if len(labels) >= 4 && labels[3] == k8sServiceLabel {
			out = append(out, ServiceRef{Namespace: labels[2], Name: labels[1]})
		}
	}
	return out
}

// ResolvePeer 调用一侧的段调的是哪个服务（命名空间、链路里的服务名）：
//  1. 被调方主机按 PeerHostCandidates 的形态认快照里真有的 K8s Service，再按对应规则（TracedName）落到链路名；
//  2. 主机认不出时，埋点写明的服务名（peer.service，约定上就是对方的 service.name）在调用方所在命名空间的链路里有时认它。
//
// 都认不出时 ok = false
func (s *ClusterSnapshot) ResolvePeer(callerNamespace, peerService, host string) (namespace, name string, ok bool) {
	for _, ref := range PeerHostCandidates(host, callerNamespace) {
		if s.hasService(ref.Namespace, ref.Name) {
			return ref.Namespace, s.TracedName(ref.Namespace, ref.Name), true
		}
	}
	if peerService != "" && callerNamespace != "" && s.SeenInTraces(callerNamespace, peerService) {
		return callerNamespace, peerService, true
	}
	return "", "", false
}

// hasService 快照里有没有这个 K8s Service
func (s *ClusterSnapshot) hasService(namespace, name string) bool {
	for i := range s.Services {
		if sv := &s.Services[i].Summary; sv.Namespace == namespace && sv.Name == name {
			return true
		}
	}
	return false
}
