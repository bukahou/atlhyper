package entrypath

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// ObjectRef 一个路由对象
type ObjectRef struct {
	Kind      string `json:"kind"` // HTTPRoute / Ingress
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// Path 一起入口事件从外面到入口经过的组件
type Path struct {
	Hosts    []string                   // 这起事件的入口域名
	Routes   []ObjectRef                // 这些域名的路由对象（从对象关系推）
	Gateways []model.EntryGateway       // 路由挂的网关（从对象关系推）
	Declared []model.EntryComponentView // 集群设置里声明的（网关之前的）
	// DeclaredUnavailable 声明的清单这一次没读到（不是没有）
	DeclaredUnavailable bool
}

// IncidentHosts 一起事件是不是入口事件、入口是哪些域名：主体是入口（namespace/ingress/背后的服务）时按快照的路由认域名；
// 外部探测类检测与条件开的（probeHosts 为它们盯的域名）也算。按字段判，⛔ 不看名字里的词
func IncidentHosts(subject string, probeHosts []string, snap *cluster.ClusterSnapshot) (hosts []string, entry bool) {
	add := func(h string) {
		if h != "" && !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	if ns, typ, name := aiops.SplitEntityKey(subject); typ == "ingress" {
		entry = true
		if snap != nil {
			for _, h := range snap.HostsOf(ns + "/" + name) {
				add(h)
			}
		}
	}
	for _, h := range probeHosts {
		entry = true
		add(h)
	}
	slices.Sort(hosts)
	return hosts, entry
}

// ForIncident 见 IncidentPaths：声明的清单读不到时照样给自动推的那一段（标出没读到，只记日志）
func (s *Service) ForIncident(ctx context.Context, clusterID, subject string, probeHosts []string, snap *cluster.ClusterSnapshot) *Path {
	hosts, entry := IncidentHosts(subject, probeHosts, snap)
	if !entry {
		return nil
	}
	p := &Path{Hosts: hosts, Routes: []ObjectRef{}, Gateways: []model.EntryGateway{}, Declared: []model.EntryComponentView{}}
	if snap != nil && len(hosts) > 0 {
		covers := func(patterns []string) bool {
			for _, pattern := range patterns {
				for _, h := range hosts {
					if hostMatches(pattern, h) {
						return true
					}
				}
			}
			return false
		}
		for _, r := range snap.HTTPRoutes {
			if covers(r.Hostnames) {
				p.Routes = append(p.Routes, ObjectRef{Kind: "HTTPRoute", Namespace: r.Namespace, Name: r.Name})
			}
		}
		for i := range snap.Ingresses {
			if ing := &snap.Ingresses[i]; covers(ingressHosts(ing)) {
				p.Routes = append(p.Routes, ObjectRef{Kind: "Ingress", Namespace: ing.Summary.Namespace, Name: ing.Summary.Name})
			}
		}
		p.Gateways = gatewaysOf(snap, func(r cluster.HTTPRoute) bool { return covers(r.Hostnames) })
	}
	declared, err := s.declared(ctx, clusterID)
	if err != nil {
		log.Warn("读入口路径的声明失败，只用自动推的那一段", "cluster", clusterID, "err", err)
		p.DeclaredUnavailable = true
		return p
	}
	p.Declared = declared
	return p
}

// RelatedReasons 路径上各组件的变更对象键 → 为什么与这起事件有关（故障链「这段时间的变更和作业」用）；nil 路径为空
func (p *Path) RelatedReasons() map[string]model.Phrase {
	out := map[string]model.Phrase{}
	if p == nil {
		return out
	}
	for _, r := range p.Routes {
		out[aiops.EntityKey(r.Namespace, strings.ToLower(r.Kind), r.Name)] = model.NewPhrase(phrases.CodeChangesRelatedEntryRoute,
			map[string]any{"kind": r.Kind, "namespace": r.Namespace, "name": r.Name})
	}
	for _, g := range p.Gateways {
		gw := map[string]any{"namespace": g.Namespace, "name": g.Name}
		out[aiops.EntityKey(g.Namespace, "gateway", g.Name)] = model.NewPhrase(phrases.CodeChangesRelatedEntryGateway, gw)
		if w := g.Workload; w != nil {
			out[aiops.EntityKey(w.Namespace, strings.ToLower(w.Kind), w.Name)] = model.NewPhrase(phrases.CodeChangesRelatedEntryGatewayWorkload, gw)
		}
	}
	for _, d := range p.Declared {
		key := aiops.EntityKey(d.Namespace, strings.ToLower(d.Kind), d.Name)
		if d.Note != "" {
			out[key] = model.NewPhrase(phrases.CodeChangesRelatedEntryDeclaredNote, map[string]any{"note": d.Note})
		} else {
			out[key] = model.NewPhrase(phrases.CodeChangesRelatedEntryDeclared, nil)
		}
	}
	return out
}

// DescribeForModel 调查上下文里「从外面到这个入口经过的组件」一节的正文（后台分析、深度分析、复盘共用）；nil 路径为空串。
// ⛔ 不写工具名（这一节也进后台摘要，后台没有工具）
func (p *Path) DescribeForModel() string {
	if p == nil {
		return ""
	}
	var b strings.Builder
	if len(p.Hosts) > 0 {
		fmt.Fprintf(&b, "入口域名：%s\n", strings.Join(p.Hosts, "、"))
	} else {
		b.WriteString("入口域名：快照里的路由没有对上这起事件的入口（网关这一段推不出）\n")
	}
	b.WriteString("从外面进来的顺序：网关之前的共用组件 → 网关 → 路由 → 后端服务。\n")
	switch {
	case p.DeclaredUnavailable:
		b.WriteString("- 网关之前：集群设置里声明的清单这一次没读到（不是没有）。\n")
	case len(p.Declared) == 0:
		b.WriteString("- 网关之前：网关之前经过什么没有声明（集群设置 → 集群 → 入口路径的清单是空的）。路由与网关对象只描述网关之后的一段，看不出网关之前还经过哪些组件，不能据此断定流量直接到网关。\n")
	default:
		b.WriteString("- 网关之前（集群设置里声明的；声明表示这个集群所有从外面进来的入口都经过它）：\n")
		for _, d := range p.Declared {
			fmt.Fprintf(&b, "  - %s %s/%s", d.Kind, d.Namespace, d.Name)
			if d.Note != "" {
				fmt.Fprintf(&b, "（说明：%s）", d.Note)
			}
			b.WriteString("\n")
		}
	}
	if len(p.Gateways) == 0 {
		b.WriteString("- 网关：路由没有挂在 Gateway 上（原生 Ingress，或没有对上路由），入口控制器是谁从对象关系里看不出。\n")
	}
	for _, g := range p.Gateways {
		fmt.Fprintf(&b, "- 网关（路由挂的 Gateway，从 K8s 对象关系得出）：%s/%s", g.Namespace, g.Name)
		if g.ClassName != "" {
			fmt.Fprintf(&b, "（类 %s）", g.ClassName)
		}
		if w := g.Workload; w != nil {
			fmt.Fprintf(&b, "；背后的工作负载：%s %s/%s\n", w.Kind, w.Namespace, w.Name)
		} else {
			fmt.Fprintf(&b, "；背后的工作负载推不出（%s）\n", workloadUnknownText(g.WorkloadUnknown))
		}
	}
	if len(p.Routes) > 0 {
		refs := make([]string, 0, len(p.Routes))
		for _, r := range p.Routes {
			refs = append(refs, r.Kind+" "+r.Namespace+"/"+r.Name)
		}
		fmt.Fprintf(&b, "- 路由对象（从 K8s 对象关系得出）：%s\n", strings.Join(refs, "、"))
	}
	b.WriteString("这些组件这段时间的变更，在故障链「这段时间的变更和作业」里算作与这起事件有关。")
	return b.String()
}

// workloadUnknownText 推不出网关背后工作负载的原因写成话
func workloadUnknownText(why string) string {
	switch why {
	case serviceresolve.GatewayWorkloadNoSelector:
		return "网关的 Service 没有选择器，端点由网关实现自己管"
	case serviceresolve.GatewayWorkloadNoPods:
		return "网关的 Service 选中的 Pod 没有、或不同属一个工作负载"
	default:
		return "没有带 Gateway API 标签的 Service"
	}
}
