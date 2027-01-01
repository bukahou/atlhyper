package tools

// service_routing.go 域名、K8s 的 Service、链路里的服务名怎么对应

import (
	"AtlHyper/atlhyper_master/services/entrypath"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/testtools"
)

// routedBackend 域名转给的一个 K8s Service 与它对应的工作负载、链路里的服务（命名空间、名字、环境：查 query_service 用这三项）
type routedBackend struct {
	Service           string `json:"service"`
	Workload          string `json:"workload"`
	TracedName        string `json:"tracedName"`
	TracedNamespace   string `json:"tracedNamespace"`
	TracedEnvironment string `json:"tracedEnvironment,omitempty"`
}

func backendOf(snap *cluster.ClusterSnapshot, key string) routedBackend {
	ns, name, _ := strings.Cut(key, "/")
	id := tracedIdentity(snap, ns, name)
	return routedBackend{Service: key, Workload: serviceresolve.Of(snap).ResolveService(ns, name).WorkloadKey(), TracedName: id.Name, TracedNamespace: id.Namespace, TracedEnvironment: id.Env}
}

// tracedIdentity K8s Service 在链路里的服务身份（按 K8s 落点反查）；对不上时原样（命名空间与名字照旧、不带环境）
func tracedIdentity(snap *cluster.ClusterSnapshot, k8sNamespace, k8sName string) serviceresolve.TracedIdentity {
	if id, ok := serviceresolve.Of(snap).TracedIdentityOf(k8sNamespace, k8sName); ok {
		return id
	}
	return serviceresolve.TracedIdentity{Namespace: k8sNamespace, Name: k8sName}
}

// entryPathForModel 这个域名从外面进来经过的组件（与调查上下文那一节同一个出处）
func entryPathForModel(p *entrypath.Path) map[string]any {
	if p == nil {
		return nil
	}
	declared := make([]map[string]string, 0, len(p.Declared))
	for _, c := range p.Declared {
		declared = append(declared, map[string]string{"namespace": c.Namespace, "kind": c.Kind, "name": c.Name, "note": c.Note})
	}
	note := "declared 是集群设置里声明的、网关之前的共用组件，表示这个集群所有从外面进来的入口都经过它；gateways 与 routes 从 K8s 对象关系得出"
	switch {
	case p.DeclaredUnavailable:
		note += "；声明的清单这一次没读到（不是没有）"
	case len(p.Declared) == 0:
		note += "；declared 为空 = 网关之前经过什么没有声明，路由与网关对象看不出网关之前还经过哪些组件"
	}
	return map[string]any{"routes": p.Routes, "gateways": p.Gateways, "declared": declared, "note": note}
}

// hostRoutes 对外域名 → 后端；测试工具名单命名空间里的后端在读到时就去掉，后端全在名单里的域名整条不列（条数随之）
func hostRoutes(snap *cluster.ClusterSnapshot, host string, hidden testtools.List) map[string]any {
	type route struct {
		Host     string          `json:"host"`
		Backends []routedBackend `json:"backends"`
	}
	routes := []route{}
	for _, r := range snap.Routes {
		if host != "" && !strings.EqualFold(r.Host, host) {
			continue
		}
		rt := route{Host: r.Host, Backends: []routedBackend{}}
		for _, b := range r.Backends {
			if ns, _, _ := strings.Cut(b, "/"); hidden.HasNamespace(ns) {
				continue
			}
			rt.Backends = append(rt.Backends, backendOf(snap, b))
		}
		if len(rt.Backends) == 0 && len(r.Backends) > 0 {
			continue
		}
		routes = append(routes, rt)
		if len(routes) == maxRoutingHosts {
			break
		}
	}
	out := map[string]any{"routes": routes, "count": len(routes)}
	if len(snap.Routes) == 0 {
		out["note"] = "集群快照里没有入口路由（Station 或 v3 的 Agent 版本较旧时不上报）"
	}
	return out
}

func serviceMapping(snap *cluster.ClusterSnapshot, namespace, name string) map[string]any {
	target := serviceresolve.Of(snap).ResolveService(namespace, name)
	pods := make([]string, 0, min(len(target.Pods), maxRoutingPods))
	for _, p := range target.Pods {
		if len(pods) == maxRoutingPods {
			break
		}
		pods = append(pods, p.Summary.Name)
	}
	var k8sService string
	for i := range snap.Services {
		if s := &snap.Services[i].Summary; s.Namespace == namespace && s.Name == name {
			k8sService = namespace + "/" + name
		}
	}
	var hosts []string
	for _, r := range snap.Routes {
		for _, b := range r.Backends {
			if b == namespace+"/"+name && !slices.Contains(hosts, r.Host) {
				hosts = append(hosts, r.Host)
			}
		}
	}
	traced := tracedIdentity(snap, namespace, name)
	out := map[string]any{
		"namespace": namespace, "name": name, "k8sService": k8sService,
		"workload": target.WorkloadKey(), "pods": pods, "podCount": len(target.Pods),
		"tracedName": traced.Name, "tracedNamespace": traced.Namespace, "hosts": hosts,
	}
	if traced.Env != "" {
		out["tracedEnvironment"] = traced.Env
	}
	return out
}
