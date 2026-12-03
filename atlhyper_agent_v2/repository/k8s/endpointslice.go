package k8s

import (
	"sort"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"

	discoveryv1 "k8s.io/api/discovery/v1"
)

// maxBackendEndpoints 一个 Service 在快照里最多列多少个端点（按地址排序取前面的）；计数仍是全部
const maxBackendEndpoints = 100

// AttachBackends 把 EndpointSlice 按 kubernetes.io/service-name 标签挂到同命名空间的 Service 上：
// 多个分片合并、地址去重（换分片时同一地址会短暂出现两次，有一次就绪就算就绪）；就绪条件为空按就绪算（K8s 约定）。
// 没有分片的 Service 不动（Backends 留空，Master 退回按选择器认 Pod）
func AttachBackends(services []cluster.Service, slices []discoveryv1.EndpointSlice) {
	type key struct{ ns, name string }
	type acc struct {
		slices    int
		endpoints map[string]*cluster.BackendEndpoint
		ports     map[cluster.EndpointPort]bool
	}
	byService := map[key]*acc{}
	for i := range slices {
		s := &slices[i]
		name := s.Labels[discoveryv1.LabelServiceName]
		if name == "" {
			continue
		}
		k := key{s.Namespace, name}
		a := byService[k]
		if a == nil {
			a = &acc{endpoints: map[string]*cluster.BackendEndpoint{}, ports: map[cluster.EndpointPort]bool{}}
			byService[k] = a
		}
		a.slices++
		for _, p := range s.Ports {
			a.ports[endpointPort(p)] = true
		}
		for j := range s.Endpoints {
			ep := &s.Endpoints[j]
			ready := ep.Conditions.Ready == nil || *ep.Conditions.Ready
			for _, addr := range ep.Addresses {
				if got, ok := a.endpoints[addr]; ok {
					got.Ready = got.Ready || ready
					continue
				}
				be := &cluster.BackendEndpoint{Address: addr, Ready: ready}
				if ep.NodeName != nil {
					be.NodeName = *ep.NodeName
				}
				if ep.Zone != nil {
					be.Zone = *ep.Zone
				}
				if ep.TargetRef != nil {
					be.TargetRef = &model_v3.K8sRef{Kind: ep.TargetRef.Kind, Namespace: ep.TargetRef.Namespace, Name: ep.TargetRef.Name, UID: string(ep.TargetRef.UID)}
				}
				a.endpoints[addr] = be
			}
		}
	}

	for i := range services {
		svc := &services[i]
		a := byService[key{svc.Summary.Namespace, svc.Summary.Name}]
		if a == nil {
			continue
		}
		b := &cluster.ServiceBackends{Summary: cluster.BackendSummary{Slices: a.slices}}
		addrs := make([]string, 0, len(a.endpoints))
		for addr, ep := range a.endpoints {
			addrs = append(addrs, addr)
			if ep.Ready {
				b.Summary.Ready++
			} else {
				b.Summary.NotReady++
			}
		}
		b.Summary.Total = len(addrs)
		sort.Strings(addrs)
		if len(addrs) > maxBackendEndpoints {
			addrs = addrs[:maxBackendEndpoints]
		}
		for _, addr := range addrs {
			b.Endpoints = append(b.Endpoints, *a.endpoints[addr])
		}
		for p := range a.ports {
			b.Ports = append(b.Ports, p)
		}
		sort.Slice(b.Ports, func(i, j int) bool {
			if b.Ports[i].Port != b.Ports[j].Port {
				return b.Ports[i].Port < b.Ports[j].Port
			}
			return b.Ports[i].Name < b.Ports[j].Name
		})
		svc.Backends = b
	}
}

func endpointPort(p discoveryv1.EndpointPort) cluster.EndpointPort {
	out := cluster.EndpointPort{}
	if p.Name != nil {
		out.Name = *p.Name
	}
	if p.Port != nil {
		out.Port = *p.Port
	}
	if p.Protocol != nil {
		out.Protocol = string(*p.Protocol)
	}
	if p.AppProtocol != nil {
		out.AppProtocol = *p.AppProtocol
	}
	return out
}
