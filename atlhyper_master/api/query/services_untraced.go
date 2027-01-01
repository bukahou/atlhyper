// services_untraced.go 服务列表下半：没有链路数据的 K8s Service，同一个工作负载的并成一行。

package query

import (
	"sort"
	"strings"

	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// untracedServices 没有链路数据的服务：带选择器、链路里没有的 K8s Service，按命名空间、名字排序。
// 链路里的服务按对应规则（serviceresolve.Resolver.ResolveServiceEnv）认到的 K8s 落点里、同一个工作负载的 K8s Service 算同一个服务，不另列
func untracedServices(snap *cluster.ClusterSnapshot) []*cluster.Service {
	traced := map[string]bool{}
	tracedWorkloads := map[string]bool{} // 落点的 K8s 命名空间/类型/名字（cluster.ObjectKey）
	if snap.OTel != nil {
		for _, a := range snap.OTel.APMServices {
			env := a.Environment
			t := serviceresolve.Of(snap).ResolveServiceEnv(a.Namespace, a.Name, &env)
			placed := t.K8sNamespace // 按 K8s 落点：链路服务的命名空间可以与 K8s 命名空间不同
			if placed == "" {
				placed = a.Namespace
			}
			traced[a.Namespace+"/"+a.Name], traced[placed+"/"+a.Name] = true, true
			if k := t.ObjectKey(); k != "" {
				tracedWorkloads[k] = true
			}
		}
	}
	var out []*cluster.Service
	for i := range snap.Services {
		s := &snap.Services[i]
		ns, name := s.Summary.Namespace, s.Summary.Name
		if !isK8sService(s) || traced[ns+"/"+name] {
			continue
		}
		if k := serviceresolve.Of(snap).ResolveService(ns, name).ObjectKey(); k != "" && tracedWorkloads[k] {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Summary.Namespace != out[j].Summary.Namespace {
			return out[i].Summary.Namespace < out[j].Summary.Namespace
		}
		return out[i].Summary.Name < out[j].Summary.Name
	})
	return out
}

// serviceGroup 背后是同一个工作负载的几个 K8s Service：name 是这一行用的名字，also 是其余的（按名字排）
type serviceGroup struct {
	namespace, name string
	also            []string
}

// groupByWorkload 按 ResolveService 认到的工作负载把 Service 并组（选择器 → Pod → 工作负载，与服务列表其它地方同一个规则，
// ⛔ 不看名字后缀）；认不出工作负载的各自一组。一组的名字取与工作负载同名的那个，没有时取名字排第一的；按命名空间、名字排
func groupByWorkload(snap *cluster.ClusterSnapshot, services []*cluster.Service) []serviceGroup {
	type acc struct {
		workload string
		names    []string
	}
	var groups []*acc
	byKey := map[string]*acc{}
	for _, svc := range services {
		ns, name := svc.Summary.Namespace, svc.Summary.Name
		t := serviceresolve.Of(snap).ResolveService(ns, name)
		object := t.ObjectKey() // 同一个工作负载 = 落点的 K8s 命名空间、类型、名字都相同
		if object == "" {
			groups = append(groups, &acc{names: []string{ns + "/" + name}})
			continue
		}
		key := ns + "\x00" + object // 只在同一个命名空间的 Service 之间并组
		if g, ok := byKey[key]; ok {
			g.names = append(g.names, ns+"/"+name)
			continue
		}
		g := &acc{workload: ns + "/" + t.Workload, names: []string{ns + "/" + name}}
		byKey[key] = g
		groups = append(groups, g)
	}
	out := make([]serviceGroup, 0, len(groups))
	for _, g := range groups {
		sort.Strings(g.names)
		main := g.names[0]
		for _, n := range g.names {
			if n == g.workload {
				main = n
			}
		}
		ns, name, _ := strings.Cut(main, "/")
		sg := serviceGroup{namespace: ns, name: name, also: []string{}}
		for _, n := range g.names {
			if n != main {
				_, other, _ := strings.Cut(n, "/")
				sg.also = append(sg.also, other)
			}
		}
		out = append(out, sg)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].namespace != out[j].namespace {
			return out[i].namespace < out[j].namespace
		}
		return out[i].name < out[j].name
	})
	return out
}
