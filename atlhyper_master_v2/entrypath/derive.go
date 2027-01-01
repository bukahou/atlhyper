package entrypath

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// Derive 整个集群从对象关系推出来的那一段：每个被路由挂上的 Gateway（挂了哪些路由、哪些域名、背后的工作负载），
// 以及原生 Ingress。没有快照时为空列表
func Derive(snap *cluster.ClusterSnapshot) model.EntryPathDerived {
	out := model.EntryPathDerived{Gateways: []model.EntryGateway{}, Ingresses: []model.EntryIngress{}}
	if snap == nil {
		return out
	}
	out.HasSnapshot, out.GatewaysNotCollected = true, snap.GatewaysNotCollected
	out.Gateways = gatewaysOf(snap, func(cluster.HTTPRoute) bool { return true })
	for i := range snap.Ingresses {
		ing := &snap.Ingresses[i]
		out.Ingresses = append(out.Ingresses, model.EntryIngress{
			Namespace: ing.Summary.Namespace, Name: ing.Summary.Name, ClassName: ing.Spec.IngressClassName, Hosts: ingressHosts(ing),
		})
	}
	sort.Slice(out.Ingresses, func(i, j int) bool {
		a, b := out.Ingresses[i], out.Ingresses[j]
		return a.Namespace+"/"+a.Name < b.Namespace+"/"+b.Name
	})
	return out
}

// gatewaysOf 满足 keep 的 HTTPRoute 挂的 Gateway（按命名空间、名字排）
func gatewaysOf(snap *cluster.ClusterSnapshot, keep func(cluster.HTTPRoute) bool) []model.EntryGateway {
	byKey := map[string]*model.EntryGateway{}
	for _, r := range snap.HTTPRoutes {
		if !keep(r) {
			continue
		}
		for _, parent := range r.Parents {
			ns, name, ok := strings.Cut(parent, "/")
			if !ok || name == "" {
				continue
			}
			g := byKey[parent]
			if g == nil {
				g = &model.EntryGateway{Namespace: ns, Name: name, Routes: []string{}, Hosts: []string{}}
				byKey[parent] = g
			}
			if route := r.Namespace + "/" + r.Name; !slices.Contains(g.Routes, route) {
				g.Routes = append(g.Routes, route)
			}
			for _, h := range r.Hostnames {
				if h != "" && !slices.Contains(g.Hosts, h) {
					g.Hosts = append(g.Hosts, h)
				}
			}
		}
	}
	out := make([]model.EntryGateway, 0, len(byKey))
	for _, g := range byKey {
		for _, obj := range snap.Gateways {
			if obj.Namespace == g.Namespace && obj.Name == g.Name {
				g.ClassName = obj.ClassName
			}
		}
		if kind, name, why := serviceresolve.Of(snap).GatewayWorkload(g.Namespace, g.Name); name != "" {
			g.Workload = &model.WorkloadRef{Namespace: g.Namespace, Kind: kind, Name: name}
		} else {
			g.WorkloadUnknown = why
		}
		sort.Strings(g.Routes)
		sort.Strings(g.Hosts)
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Namespace+"/"+out[i].Name < out[j].Namespace+"/"+out[j].Name
	})
	return out
}

func ingressHosts(ing *cluster.Ingress) []string {
	hosts := []string{}
	for _, rule := range ing.Spec.Rules {
		if rule.Host != "" && !slices.Contains(hosts, rule.Host) {
			hosts = append(hosts, rule.Host)
		}
	}
	sort.Strings(hosts)
	return hosts
}

// hostMatches 路由写的域名（可以是 *.example.com）是否覆盖这个域名
func hostMatches(pattern, host string) bool {
	if suffix, ok := strings.CutPrefix(pattern, "*"); ok {
		return strings.HasSuffix(host, suffix) && len(host) > len(suffix)
	}
	return pattern == host
}

// candidatesOf 快照里的 Deployment / DaemonSet / StatefulSet（已声明的不列；按命名空间、种类、名字排）
func candidatesOf(snap *cluster.ClusterSnapshot, declared []model.EntryComponentView) []model.WorkloadRef {
	out := []model.WorkloadRef{}
	if snap == nil {
		return out
	}
	taken := map[model.WorkloadRef]bool{}
	for _, d := range declared {
		taken[model.WorkloadRef{Namespace: d.Namespace, Kind: d.Kind, Name: d.Name}] = true
	}
	add := func(ns, kind, name string) {
		if ref := (model.WorkloadRef{Namespace: ns, Kind: kind, Name: name}); !taken[ref] {
			out = append(out, ref)
		}
	}
	for i := range snap.Deployments {
		add(snap.Deployments[i].Summary.Namespace, "Deployment", snap.Deployments[i].Summary.Name)
	}
	for i := range snap.DaemonSets {
		add(snap.DaemonSets[i].Summary.Namespace, "DaemonSet", snap.DaemonSets[i].Summary.Name)
	}
	for i := range snap.StatefulSets {
		add(snap.StatefulSets[i].Summary.Namespace, "StatefulSet", snap.StatefulSets[i].Summary.Name)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Name < b.Name
	})
	return out
}

// EntryWorkloads 从外面进来要经过的工作负载：声明过的（全部域名都经过它），与路由挂的网关背后的（只有挂在它上面的域名）。
// 满足 aiops.EntryComponentSource
func (s *Service) EntryWorkloads(ctx context.Context, clusterID string) ([]aiops.EntryWorkload, error) {
	declared, err := s.declared(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读入口路径的声明: %w", err)
	}
	var out []aiops.EntryWorkload
	for _, d := range declared {
		out = append(out, aiops.EntryWorkload{Key: aiops.EntityKey(d.Namespace, strings.ToLower(d.Kind), d.Name), Covers: func(string) bool { return true }})
	}
	for _, g := range Derive(s.snapshotOf(clusterID)).Gateways {
		if w := g.Workload; w != nil {
			out = append(out, aiops.EntryWorkload{Key: aiops.EntityKey(w.Namespace, strings.ToLower(w.Kind), w.Name), Covers: func(host string) bool {
				return slices.ContainsFunc(g.Hosts, func(pattern string) bool { return hostMatches(pattern, host) })
			}})
		}
	}
	return out, nil
}
