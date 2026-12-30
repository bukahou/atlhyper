package tools

import (
	"AtlHyper/atlhyper_master_v2/entrypath"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/releasecompare"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/testtools"
)

const (
	maxServiceOperations = 10
	maxRoutingPods       = 10
	maxRoutingHosts      = 50
)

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
			Description: fmt.Sprintf("一个服务的详情，与服务详情页同一份（默认最近 %s，与服务页一样可以给 time_range 或 start / end 看别的时间，数与服务页顶栏选同一段时间时相同）：每秒请求、错误率、P50 / P95 / P99 延迟（毫秒）、状态、"+
				"它对应的工作负载（类型、名字、副本、容器的镜像与资源申请 / 上限）、接口按 P95 从慢到快（最多 %d 个）、谁调用它、它调用谁以及处理请求的时间里花在每个下游上的占比、"+
				"每条调用的错误率与 P95（basis=caller 时按调用方记的出站段，被调方连不上、回包丢了也算失败；basis=callee 时只有被调方的记录，调用失败可能漏算；"+
				"被调方自己记的另给，两边对不上时 mismatch 为 not_reached = 请求可能没到被调方、response_lost = 回包可能没回来）、认不出是哪个服务的对端的个数、"+
				"按基线判出的不正常指标、延迟目标（来自转到它的对外域名）、最近 24 小时里最近一次发布之后有没有变差（lastRelease；没有这一项 = 没有发布，或以前没算过）。名字给链路里的服务名或 K8s Service 名都行，结果里的 name 是链路里的名字；"+
				"slowestMs 是最慢的那一次：平均与 P95 不高、它很高时，偶尔的一次慢就在这个下游。"+
				earlierDaysText+
				"有 outsideMachines 的服务跑在不在集群里的机器上（namespace 以 _outside 开头，与集群里同名的是两个）：没有 Pod、工作负载、发布与 K8s 事件，⛔ 不要到集群里找，也不要建议重启、扩容、回滚。"+
				"没有数的项不给，note 写明是没有链路数据、这段时间没有请求，还是要先给 environment。问「某服务慢不慢、慢在哪」时先用它。",
				serviceWindowText, maxServiceOperations) + operationDescription,
			Mentions:    []toolkit.Mention{{Tools: []string{"query_traces"}, Text: "要看具体的慢请求再用 %s。"}},
			Permission:  toolkit.PermAPMSummaryRead,
			Sensitivity: toolkit.S0Shape,
			Refs:        func(p queryServiceParams) []toolkit.Ref { return serviceRef(p.Namespace + "/" + p.Name) },
			Refine:      environmentProp,
			Handler: func(ctx context.Context, clusterID string, p queryServiceParams) (string, error) {
				switch {
				case p.Release != "":
					return queryRelease(ctx, d, clusterID, p)
				case p.Operation != "":
					return queryOperation(ctx, d, clusterID, p, time.Now())
				}
				if d.Services == nil {
					return "", errNotWired("服务详情")
				}
				win, text, err := serviceWindow(ctx, d, clusterID, p, time.Now())
				if err != nil {
					return "", err
				}
				detail, err := d.Services.GetServiceDetail(ctx, clusterID, p.Namespace, p.Name, win, envFilter(p.Environment))
				if err != nil {
					return "", fmt.Errorf("读服务详情失败: %w", err)
				}
				// 名单命名空间里的服务：与链路里没有这个服务同样的回答
				if detail == nil || hiddenOf(ctx).HasNamespace(p.Namespace) || hiddenOf(ctx).HasNamespace(detail.Service.Namespace) {
					return "", fmt.Errorf("%w：%s里链路中没有服务 %s/%s，也没有这个名字的 K8s Service%s", toolkit.ErrInvalidParams, text, p.Namespace, p.Name, toolkit.MentionIn(ctx, routingHint))
				}
				out := serviceForModel(detail, text)
				if s := detail.Service; s.Traced {
					now := time.Now()
					w, _, _, _ := serviceWindowOf(p, now) // 上面已经查过，参数一定合格
					if err := addEarlierDays(ctx, out, w, now, s.P95Ms, d.serviceHours(clusterID, s.Namespace, s.Name, s.Environment)); err != nil {
						return "", err
					}
				}
				return marshal(out)
			},
		}),
		toolkit.MustDefine(toolkit.Spec[queryRoutingParams]{
			Name: "query_routing",
			Description: "入口与服务名的对应，与服务页、事件页同一套规则：对外域名（HTTPRoute 与 Ingress 合起来）转给哪些 K8s Service；" +
				"一个服务（链路里的服务名或 K8s Service 名）对应哪个工作负载、哪些 Pod、链路里叫什么、哪些域名转给它。" +
				"按域名查时还带 entryPath：这个入口从外面进来经过的组件（路由对象、路由挂的网关，以及集群设置里声明的网关之前的共用组件）。" +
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
			Handler: func(ctx context.Context, clusterID string, p queryRoutingParams) (string, error) {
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
				routes := hostRoutes(snap, p.Host, hiddenOf(ctx))
				if p.Host != "" && routes["count"] == 0 && len(snap.Routes) > 0 {
					return "", fmt.Errorf("%w：集群里没有对外域名 %q（host 写域名；按服务查给 namespace 与 name）", toolkit.ErrNotFound, p.Host)
				}
				if p.Host != "" && d.EntryPaths != nil {
					routes["entryPath"] = entryPathForModel(d.EntryPaths.ForIncident(ctx, clusterID, "", []string{strings.ToLower(p.Host)}, snap))
				}
				return marshal(routes)
			},
		}),
	}
}

// routingHint 链路里找不到服务时指一条路（清单上有 query_routing 才点名）
var routingHint = toolkit.Mention{Tools: []string{"query_routing"}, Text: "（可以用 %s 查 K8s 名字对应的链路服务名）"}

// serviceForModel 服务详情写给模型的样子（与服务详情页同一份数）。没有统计时不给请求量、错误率、延迟这几项（⛔ 不给 0），note 写明是哪一种没有：
// 要先选环境、有链路数据但这段时间没有请求、没有链路数据
func serviceForModel(d *model.ServiceDetailView, window string) map[string]any {
	s := d.Service
	ops := d.Operations
	if len(ops) > maxServiceOperations {
		ops = ops[:maxServiceOperations]
	}
	out := map[string]any{
		"window": window, "name": s.Name, "namespace": s.Namespace, "traced": s.Traced || d.SeenInTraces, "status": s.Status.Code,
		"incidentId": s.IncidentID, "workload": d.Workload, "operations": ops, "callers": callsForModel(d.Callers), "callees": callsForModel(d.Callees),
		// 调用的数按 basis 那一方的记录（caller = 调用方记的出站段；callee = 只有被调方记的，调用失败可能漏算），
		// 被调方记的另给（calleeCalls / calleeErrorPct / calleeP95Ms），对不上时 mismatch 给码；认不出的对端只有个数
		"calleesUnresolved": d.CalleesUnresolved, "callsTruncated": d.CallsTruncated,
		"abnormal": d.Abnormal, "latencyTarget": d.LatencyTarget,
	}
	if s.Environment != "" {
		out["environment"] = s.Environment
	}
	if r := d.Release; r != nil {
		out["lastRelease"] = map[string]string{"at": r.At, "after": releasecompare.DescribeOutcome(*r)}
	}
	var notes []string
	if s.Outside != nil {
		out["outsideMachines"] = s.Outside.Machines
		delete(out, "workload")
		notes = append(notes, "它跑在不在集群里的机器上（outsideMachines），集群里没有它的 Pod、工作负载与发布")
	}
	if v := d.ViaK8sService; v != nil {
		out["k8sService"] = v.Namespace + "/" + v.Name
		notes = append(notes, fmt.Sprintf("按 K8s Service %s/%s 认到链路里的服务 %s/%s，下面都是这个链路服务的数；查链路、日志、错误时用链路里的名字", v.Namespace, v.Name, s.Namespace, s.Name))
	}
	switch {
	case s.Traced:
		out["rps"], out["errorPct"], out["p50Ms"], out["p95Ms"], out["p99Ms"] = s.RPS, s.ErrorPct, s.P50Ms, s.P95Ms, s.P99Ms
		if note := samplingNote(s.Sampling); note != "" {
			notes = append(notes, note)
		}
	case d.EnvironmentRequired:
		names := make([]string, 0, len(d.Environments))
		for _, e := range d.Environments {
			names = append(names, e.Name)
		}
		out["environments"] = names
		notes = append(notes, "这个服务在几个环境里都有数据，不合在一起算：给 environment 再查一次（environments 里的空串是没报环境的那个，按环境筛不出它）")
	case d.SeenInTraces:
		notes = append(notes, "这个服务有链路数据，但这段时间里没有请求：请求量、错误率、延迟没有数，不是 0")
	default:
		delete(out, "operations")
		// 别的服务调它、它调别的服务，另一头记了的照给；都没有时不给空的
		if len(d.Callers) == 0 && len(d.Callees) == 0 && d.CalleesUnresolved.Calls == 0 {
			for _, k := range []string{"callers", "callees", "calleesUnresolved", "callsTruncated"} {
				delete(out, k)
			}
		}
		notes = append(notes, "它自己没有链路数据：请求量、错误率、延迟和接口都没有数，不是 0")
	}
	if len(notes) > 0 {
		out["note"] = strings.Join(notes, "。")
	}
	return out
}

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
