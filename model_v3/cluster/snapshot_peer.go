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

// PeerCaller 调用一侧的段是谁发的：Namespace 调用方的服务命名空间（身份）；K8sNamespace 调用方实际跑在哪个 K8s 命名空间
// （认短主机名用；不在 K8s 里为空）。两者各是各的，⛔ 不拿一个当另一个用
type PeerCaller struct {
	Namespace    string
	K8sNamespace string
}

// PeerTarget 认出的被调方：服务身份（命名空间，链路里的服务名，环境）。环境认不准时为空
type PeerTarget struct {
	Namespace, Name, Env string
}

// ResolvePeer 调用一侧的段调的是哪个服务：
//  1. 被调方主机是 IP 时，只认快照里某个 K8s Service 的 ClusterIP（⛔ 不认 Pod IP、外部 IP）；
//     不是 IP 时按 PeerHostCandidates 的形态认快照里真有的 K8s Service（短主机名在调用方的 K8s 命名空间里认，没有就不认）；
//     认出 K8s Service 后按 K8s 落点反查被调方的服务身份（ServiceAt）；
//  2. 主机认不出时，埋点写明的服务名（peer.service，约定上就是对方的 service.name）在调用方的服务命名空间的链路里有时认它。
//
// 都认不出时 ok = false
func (s *ClusterSnapshot) ResolvePeer(caller PeerCaller, peerService, host string) (PeerTarget, bool) {
	if ref, ok := s.serviceByClusterIP(host); ok {
		return s.ServiceAt(ref.Namespace, ref.Name), true
	}
	for _, ref := range PeerHostCandidates(host, caller.K8sNamespace) {
		if s.hasService(ref.Namespace, ref.Name) {
			return s.ServiceAt(ref.Namespace, ref.Name), true
		}
	}
	if peerService != "" && caller.Namespace != "" && s.SeenInTraces(caller.Namespace, peerService) {
		return PeerTarget{Namespace: caller.Namespace, Name: peerService, Env: s.onlyEnv(caller.Namespace, peerService)}, true
	}
	return PeerTarget{}, false
}

// ServiceAt K8s Service（K8s 命名空间、名字）背后的服务身份：命名空间与链路名按 K8s 落点反查（TracedIdentityOf，
// 服务命名空间与 K8s 命名空间不同也认得出）；服务清单里带这个 K8s 落点、这个链路名的行只有一个（命名空间，环境）时就是它；
// 几行时命名空间取它们共同的（不同时取反查到的）、环境为空；一行都没有（闲下来、旧版 Agent 不带 K8s 落点）时环境按
// 服务清单里这个服务只有一个环境时认。反查不到时命名空间取 K8s 命名空间、名字原样
func (s *ClusterSnapshot) ServiceAt(k8sNamespace, k8sName string) PeerTarget {
	id, ok := s.TracedIdentityOf(k8sNamespace, k8sName)
	if !ok {
		id = TracedIdentity{Namespace: k8sNamespace, Name: k8sName}
	}
	if s.OTel != nil {
		var hit []PeerTarget
		for i := range s.OTel.APMServices {
			a := &s.OTel.APMServices[i]
			if a.Name == id.Name && a.K8sNamespace == k8sNamespace {
				hit = appendPeer(hit, PeerTarget{Namespace: a.Namespace, Name: a.Name, Env: a.Environment})
			}
		}
		if len(hit) == 1 {
			return hit[0]
		}
		if len(hit) == 0 {
			return PeerTarget{Namespace: id.Namespace, Name: id.Name, Env: s.onlyEnv(id.Namespace, id.Name)}
		}
		ns := hit[0].Namespace
		for _, h := range hit[1:] {
			if h.Namespace != ns {
				ns = id.Namespace
				break
			}
		}
		return PeerTarget{Namespace: ns, Name: id.Name}
	}
	return PeerTarget{Namespace: id.Namespace, Name: id.Name}
}

func appendPeer(list []PeerTarget, t PeerTarget) []PeerTarget {
	for _, x := range list {
		if x == t {
			return list
		}
	}
	return append(list, t)
}

// onlyEnv 服务清单里这个（命名空间，服务名）只有一个环境时给它，否则空串
func (s *ClusterSnapshot) onlyEnv(namespace, name string) string {
	if s.OTel == nil {
		return ""
	}
	env, n := "", 0
	seen := map[string]bool{}
	for i := range s.OTel.APMServices {
		a := &s.OTel.APMServices[i]
		if a.Namespace == namespace && a.Name == name && !seen[a.Environment] {
			seen[a.Environment] = true
			env = a.Environment
			n++
		}
	}
	if n != 1 {
		return ""
	}
	return env
}

// serviceByClusterIP 主机是 IP 时，快照里 ClusterIP（含双栈的几个）是它的 K8s Service；无头 Service（None）不算
func (s *ClusterSnapshot) serviceByClusterIP(host string) (ServiceRef, bool) {
	host = strings.TrimSpace(host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return ServiceRef{}, false
	}
	for i := range s.Services {
		svc := &s.Services[i]
		ips := append(append([]string{svc.Summary.ClusterIP}, svc.Spec.ClusterIPs...), svc.Network.ClusterIPs...)
		for _, v := range ips {
			if v != "" && v != "None" && net.ParseIP(v).Equal(ip) {
				return ServiceRef{Namespace: svc.Summary.Namespace, Name: svc.Summary.Name}, true
			}
		}
	}
	return ServiceRef{}, false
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
