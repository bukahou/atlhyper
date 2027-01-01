package middlewareusers

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"slices"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/middleware"
)

// locator 一个地址是哪一套
type locator struct {
	serviceresolve.Resolver
	systemOf map[middleware.PodRef]string // 实例 → 它是哪一套的
	kindOf   map[string]string
	nodes    map[string]bool // 节点的名字与各个地址
}

func locatorOf(snap *cluster.ClusterSnapshot) *locator {
	l := &locator{Resolver: serviceresolve.Of(snap), systemOf: map[middleware.PodRef]string{}, kindOf: map[string]string{}, nodes: map[string]bool{}}
	for i := range snap.Middleware.Systems {
		s := &snap.Middleware.Systems[i]
		l.kindOf[s.ID] = s.Kind
		for j := range s.Instances {
			l.systemOf[middleware.PodRef{Namespace: s.Namespace, Name: s.Instances[j].Pod}] = s.ID
		}
	}
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		l.nodes[strings.ToLower(n.GetName())] = true
		for _, a := range n.Addresses.All {
			l.nodes[strings.ToLower(a.Address)] = true
		}
	}
	return l
}

// addressOf 主机与端口写成一段；主机里已经带着端口时用它的
func addressOf(host, port string) string {
	host, port = splitAddress(host, port)
	switch {
	case host == "":
		return ""
	case port == "":
		return host
	}
	return net.JoinHostPort(host, port)
}

// splitAddress 小写、去掉末尾的点与方括号；主机里带着端口的拆开
func splitAddress(host, port string) (string, string) {
	host = strings.TrimSpace(host)
	if h, p, err := net.SplitHostPort(host); err == nil {
		host = h
		if port == "" {
			port = p
		}
	}
	return strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), ".")), port
}

// locate 这一行调的是哪一处：认出来的一套给它的编号；对不上的另给是怎样的一处
func (l *locator) locate(c *middleware.Call) (string, *Place) {
	kind := strings.ToLower(c.System)
	named := func(why, address string, candidates []string) (string, *Place) {
		key := why
		if address != "" { // 编号要给看不到地址的人用，不把地址写在里面
			sum := sha256.Sum256([]byte(address))
			key = hex.EncodeToString(sum[:6])
		}
		id := strings.Join([]string{"traces", kind, key}, "/")
		return id, &Place{ID: id, Kind: kind, Address: address, Why: why, Candidates: candidates}
	}
	address := addressOf(c.Host, c.Port)
	if address == "" {
		return named(WhyNoAddress, "", nil)
	}
	var systems []string
	known, own := false, true
	for _, one := range strings.FieldsFunc(c.Host, func(r rune) bool { return r == ',' || r == '|' || r == ' ' }) { // 哨兵、集群的客户端会把几个地址写在一起
		host, port := splitAddress(one, c.Port)
		if isOwnMachine(host) {
			continue
		}
		own = false
		pods, here := l.podsAt(host, port, c.K8sNamespace)
		known = known || here
		for _, pod := range pods {
			if id := l.systemOf[pod]; id != "" {
				systems = merged(systems, id)
			}
		}
	}
	if len(systems) > 1 { // 几套共用一个地址、又没有写端口时，只看应用说的种类对得上的
		if same := slices.DeleteFunc(slices.Clone(systems), func(id string) bool { return !speaks(l.kindOf[id], kind) }); len(same) > 0 {
			systems = same
		}
	}
	switch {
	case len(systems) == 1:
		return systems[0], nil
	case len(systems) > 1:
		return named(WhyAmbiguous, address, systems)
	case own:
		return named(WhyOwnMachine, "", nil)
	case known:
		return named(WhyNotRecognized, address, nil)
	}
	return named(WhyOutside, address, nil)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// isOwnMachine 套接字文件、localhost、回环地址
func isOwnMachine(host string) bool {
	if strings.Contains(host, "/") || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// speaks 应用写的种类（OpenTelemetry 的 db.system.name，新旧两种取值）说的是不是这一种的协议：TiDB 用 MySQL 的
func speaks(kind, system string) bool {
	switch kind {
	case middleware.KindTiDB, middleware.KindMySQL:
		return system == "mysql" || system == "mariadb" || system == "tidb"
	case middleware.KindRedis:
		return system == "redis" || system == "valkey"
	}
	return kind == system
}

// podsAt 这个地址后面是哪些 Pod。here 为假：不是这个集群里的地址
func (l *locator) podsAt(host, port, callerNamespace string) (pods []middleware.PodRef, here bool) {
	ip := net.ParseIP(host)
	for i := range l.Services {
		svc := &l.Services[i]
		if !l.answersAt(svc, ip, host, port, callerNamespace) {
			continue
		}
		if svc.IsExternalName() {
			target, _ := splitAddress(cmpOr(svc.Spec.ExternalName, svc.Summary.ExternalName), "")
			if target != host {
				more, inside := l.podsAt(target, port, svc.GetNamespace())
				pods, here = append(pods, more...), here || inside
			}
			continue
		}
		here = true
		if b := l.SelectedBackends(svc); b != nil {
			for _, e := range b.Endpoints {
				if e.TargetRef != nil && e.TargetRef.Name != "" {
					pods = append(pods, middleware.PodRef{Namespace: svc.GetNamespace(), Name: e.TargetRef.Name})
				}
			}
		}
	}
	for i := range l.Pods {
		p := &l.Pods[i]
		if ip != nil && hasIP(append([]string{p.Status.PodIP}, p.Status.PodIPs...), ip) && (!p.Spec.HostNetwork || listensOn(p, port)) || ip == nil && l.isPodName(host, p, callerNamespace) {
			pods, here = append(pods, middleware.PodRef{Namespace: p.Summary.Namespace, Name: p.Summary.Name}), true
		}
	}
	return pods, here || l.nodes[host]
}

// answersAt 这个 Service 是不是在这个地址上：名字、ClusterIP、对外的地址要端口对得上（几个 Service 可以共用一个对外的地址），节点的地址要是它的 NodePort
func (l *locator) answersAt(svc *cluster.Service, ip net.IP, host, port, callerNamespace string) bool {
	if ip == nil {
		if slices.ContainsFunc(serviceresolve.PeerHostCandidates(host, callerNamespace), func(r cluster.ServiceRef) bool {
			return r.Namespace == svc.GetNamespace() && r.Name == svc.GetName()
		}) {
			return true
		}
	}
	outward := slices.Concat(svc.Network.LoadBalancerIngress, svc.Network.ExternalIPs, svc.Spec.ExternalIPs)
	at := slices.Concat([]string{svc.Summary.ClusterIP}, svc.Spec.ClusterIPs, svc.Network.ClusterIPs, outward)
	if hasIP(at, ip) || ip == nil && slices.ContainsFunc(outward, func(a string) bool { return strings.EqualFold(strings.TrimSuffix(a, "."), host) }) {
		return port == "" || slices.ContainsFunc(svc.Ports, func(p cluster.ServicePort) bool { return strconv.Itoa(int(p.Port)) == port })
	}
	return port != "" && l.nodes[host] && slices.ContainsFunc(svc.Ports, func(p cluster.ServicePort) bool { return p.NodePort != 0 && strconv.Itoa(int(p.NodePort)) == port })
}

func hasIP(list []string, ip net.IP) bool {
	return ip != nil && slices.ContainsFunc(list, func(a string) bool { return ip.Equal(net.ParseIP(a)) })
}

// listensOn 用主机网络的 Pod 与节点同一个地址，要它自己写了这个端口才算
func listensOn(p *cluster.Pod, port string) bool {
	return port != "" && slices.ContainsFunc(p.Containers, func(c cluster.PodContainerDetail) bool {
		return slices.ContainsFunc(c.Ports, func(cp cluster.ContainerPort) bool { return strconv.Itoa(int(cp.ContainerPort)) == port })
	})
}

// isPodName 无头 Service 下一个 Pod 的名字的几种写法：<pod>.<svc>（同命名空间）、<pod>.<svc>.<ns>；带 .svc 的由 Service 一侧认
func (l *locator) isPodName(host string, p *cluster.Pod, callerNamespace string) bool {
	labels := strings.Split(host, ".")
	switch len(labels) {
	case 2:
		labels = append(labels, callerNamespace)
	case 3:
	default:
		return false
	}
	return labels[0] == p.Summary.Name && labels[2] == p.Summary.Namespace && slices.ContainsFunc(l.Services, func(s cluster.Service) bool {
		return s.GetNamespace() == labels[2] && s.GetName() == labels[1]
	})
}
