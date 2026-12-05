package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

const (
	maxServiceOperations = 10
	maxRoutingPods       = 10
	maxRoutingHosts      = 50
)

type queryServiceParams struct {
	Namespace string `json:"namespace" jsonschema:"服务的命名空间"`
	Name      string `json:"name" jsonschema:"服务名（链路里的服务名，或 K8s Service 的名字）"`
}

type queryRoutingParams struct {
	Host      string `json:"host,omitempty" jsonschema:"只看这个对外域名转给谁；不填且没给服务时列出全部域名"`
	Namespace string `json:"namespace,omitempty" jsonschema:"查一个服务的对应：命名空间（与 name 一起给）"`
	Name      string `json:"name,omitempty" jsonschema:"查一个服务的对应：链路里的服务名或 K8s Service 的名字"`
}

// serviceTools 服务详情（服务页同一份）与入口、服务名的对应（与服务页、事件页同一套对应规则）
func serviceTools(d Deps) []*toolkit.Tool {
	return []*toolkit.Tool{
		toolkit.MustDefine(toolkit.Spec[queryServiceParams]{
			Name: "query_service",
			Description: fmt.Sprintf("一个服务的详情，与服务详情页同一份（最近 %s，服务页的默认窗口）：每秒请求、错误率、P50 / P95 / P99 延迟（毫秒）、状态、"+
				"它对应的工作负载（类型、名字、副本、容器的镜像与资源申请 / 上限）、接口按 P95 从慢到快（最多 %d 个）、谁调用它、它调用谁以及处理请求的时间里花在每个下游上的占比、"+
				"按基线判出的不正常指标、延迟目标（来自转到它的对外域名）。问「某服务慢不慢、慢在哪」时先用它；要看具体的慢请求再用 query_traces。",
				serviceWindowText, maxServiceOperations),
			Permission:  toolkit.PermAPMSummaryRead,
			Sensitivity: toolkit.S0Shape,
			Refs:        func(p queryServiceParams) []toolkit.Ref { return serviceRef(p.Namespace + "/" + p.Name) },
			Handler: func(ctx context.Context, clusterID string, p queryServiceParams) (string, error) {
				if d.Services == nil {
					return "", errNotWired("服务详情")
				}
				detail, err := d.Services.GetServiceDetail(ctx, clusterID, p.Namespace, p.Name, nil)
				if err != nil {
					return "", fmt.Errorf("读服务详情失败: %w", err)
				}
				if detail == nil {
					return "", fmt.Errorf("%w：链路里没有服务 %s/%s（可以用 query_routing 查 K8s 名字对应的链路服务名）", toolkit.ErrInvalidParams, p.Namespace, p.Name)
				}
				return marshal(serviceForModel(detail))
			},
		}),
		toolkit.MustDefine(toolkit.Spec[queryRoutingParams]{
			Name: "query_routing",
			Description: "入口与服务名的对应，与服务页、事件页同一套规则：对外域名（HTTPRoute 与 Ingress 合起来）转给哪些 K8s Service；" +
				"一个服务（链路里的服务名或 K8s Service 名）对应哪个工作负载、哪些 Pod、链路里叫什么、哪些域名转给它。" +
				"查「入口怎么对外暴露」「链路里的服务对应哪个 Deployment」时用它；⛔ 不要把链路里的服务名当成 Pod 标签去查。",
			Permission:  toolkit.PermClusterRead,
			Sensitivity: toolkit.S0Shape,
			Refs: func(p queryRoutingParams) []toolkit.Ref {
				if p.Host != "" {
					return []toolkit.Ref{{Kind: toolkit.RefIngress, Name: p.Host}}
				}
				if p.Name != "" {
					return serviceRef(p.Namespace + "/" + p.Name)
				}
				return nil
			},
			Handler: func(_ context.Context, clusterID string, p queryRoutingParams) (string, error) {
				if d.Snapshots == nil {
					return "", errNotWired("集群快照")
				}
				if (p.Namespace == "") != (p.Name == "") {
					return "", fmt.Errorf("%w：查一个服务时 namespace 与 name 一起给", toolkit.ErrInvalidParams)
				}
				snap, err := d.Snapshots.GetSnapshot(clusterID)
				if err != nil {
					return "", fmt.Errorf("读集群快照失败: %w", err)
				}
				if snap == nil {
					return "", fmt.Errorf("%w：%s", ErrNoClusterData, clusterID)
				}
				if p.Name != "" {
					return marshal(serviceMapping(snap, p.Namespace, p.Name))
				}
				return marshal(hostRoutes(snap, p.Host))
			},
		}),
	}
}

// serviceWindowText 服务详情不带时间窗时的统计窗口（与服务页默认一致）
const serviceWindowText = "15 分钟"

func serviceForModel(d *model.ServiceDetailView) map[string]any {
	s := d.Service
	ops := d.Operations
	if len(ops) > maxServiceOperations {
		ops = ops[:maxServiceOperations]
	}
	out := map[string]any{
		"window": "最近 " + serviceWindowText, "name": s.Name, "namespace": s.Namespace, "traced": s.Traced,
		"rps": s.RPS, "errorPct": s.ErrorPct, "p50Ms": s.P50Ms, "p95Ms": s.P95Ms, "p99Ms": s.P99Ms, "status": s.Status.Code,
		"incidentId": s.IncidentID, "workload": d.Workload, "operations": ops, "callers": d.Callers, "callees": d.Callees,
		"abnormal": d.Abnormal, "latencyTarget": d.LatencyTarget,
	}
	return out
}

// routedBackend 域名转给的一个 K8s Service 与它对应的工作负载、链路里的名字
type routedBackend struct {
	Service    string `json:"service"`
	Workload   string `json:"workload"`
	TracedName string `json:"tracedName"`
}

func backendOf(snap *cluster.ClusterSnapshot, key string) routedBackend {
	ns, name, _ := strings.Cut(key, "/")
	return routedBackend{Service: key, Workload: snap.ResolveService(ns, name).WorkloadKey(), TracedName: snap.TracedName(ns, name)}
}

func hostRoutes(snap *cluster.ClusterSnapshot, host string) map[string]any {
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
			rt.Backends = append(rt.Backends, backendOf(snap, b))
		}
		routes = append(routes, rt)
		if len(routes) == maxRoutingHosts {
			break
		}
	}
	out := map[string]any{"routes": routes, "count": len(routes)}
	if len(snap.Routes) == 0 {
		out["note"] = "集群快照里没有入口路由（Agent 版本较旧时不上报）"
	}
	return out
}

func serviceMapping(snap *cluster.ClusterSnapshot, namespace, name string) map[string]any {
	target := snap.ResolveService(namespace, name)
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
	return map[string]any{
		"namespace": namespace, "name": name, "k8sService": k8sService,
		"workload": target.WorkloadKey(), "pods": pods, "podCount": len(target.Pods),
		"tracedName": snap.TracedName(namespace, name), "hosts": hosts,
	}
}
