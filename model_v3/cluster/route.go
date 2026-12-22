package cluster

import (
	"slices"
	"sort"
	"time"
)

// HostRoute 一个对外域名与它背后的服务。Agent 把 Gateway API HTTPRoute 与 Ingress 合并成这一种形态，
// Master 的路由映射（SLO 入口、外部探测能配哪些域名）按它认域名
type HostRoute struct {
	Host     string   `json:"host"`
	Backends []string `json:"backends"` // namespace/service，与 SLO 的 serviceKey 同一格式
}

// HTTPRoute Gateway API 的一条 HTTPRoute（资源页列出用，只有形状级的字段）
type HTTPRoute struct {
	Namespace string   `json:"namespace"`
	Name      string   `json:"name"`
	Hostnames []string `json:"hostnames"`
	// Parents 挂在哪些 Gateway 上（namespace/name；parentRefs 没写命名空间的按 HTTPRoute 自己的补）
	Parents []string `json:"parents"`
	// Backends 转给哪些 Service（namespace/service:port，去重、排序；没写命名空间的按 HTTPRoute 自己的补）
	Backends []string `json:"backends"`
	// Rules 有几条规则
	Rules int `json:"rules"`
	// Accepted 挂的 Gateway 都接受了它（status.parents[].conditions 里 Accepted 全是 True）；还没有状态时为 nil
	Accepted  *bool     `json:"accepted"`
	CreatedAt time.Time `json:"createdAt"`
}

// Gateway Gateway API 的一个 Gateway（资源页列出用，只有形状级的字段；证书只有名字，没有内容）
type Gateway struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	ClassName string `json:"className"`
	// Listeners 监听：端口、协议、允许的域名、引用的证书
	Listeners []GatewayListener `json:"listeners"`
	// AttachedRoutes 挂在它上面的路由条数（status.listeners[].attachedRoutes 相加；还没有状态为 0）
	AttachedRoutes int32 `json:"attachedRoutes"`
	// Ready 状态正常：status.conditions 里 Accepted 与 Programmed 都是 True；还没有状态（或没有这两个条件）为 nil
	Ready     *bool     `json:"ready"`
	CreatedAt time.Time `json:"createdAt"`
}

// GatewayListener Gateway 的一个监听
type GatewayListener struct {
	Name     string `json:"name"`
	Port     int32  `json:"port"`
	Protocol string `json:"protocol"`
	// Hostname 允许的域名（可以是 *.example.com）；没写为空 = 任意域名
	Hostname string `json:"hostname,omitempty"`
	// Certificates TLS 引用的证书（namespace/name，只有名字；没写命名空间的按 Gateway 自己的补）
	Certificates   []string `json:"certificates"`
	AttachedRoutes int32    `json:"attachedRoutes"`
}

// HostRoutesFrom 域名 → 后端 整理成按域名排序的列表（后端也排序，输出稳定）；没有域名或没有后端的跳过
func HostRoutesFrom(hostBackends map[string][]string) []HostRoute {
	out := []HostRoute{}
	for host, backends := range hostBackends {
		if host == "" || len(backends) == 0 {
			continue
		}
		b := slices.Clone(backends)
		sort.Strings(b)
		out = append(out, HostRoute{Host: host, Backends: b})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}

// HostsOf 经过这个后端服务（namespace/service）的域名，按字母序；没有为空
func (s *ClusterSnapshot) HostsOf(serviceKey string) []string {
	var hosts []string
	for _, r := range s.EntryRoutes() {
		if slices.Contains(r.Backends, serviceKey) {
			hosts = append(hosts, r.Host)
		}
	}
	return hosts // EntryRoutes 已按域名排好
}

// EntryRoutes 对外入口（域名 → 后端服务）：Agent 带了合并好的路由（HTTPRoute 与 Ingress）就用它；
// 旧版 Agent 没带时从 Ingress 推。依赖图的入口层、⌘K 搜域名都按它，不再只读 Ingress
func (s *ClusterSnapshot) EntryRoutes() []HostRoute {
	if len(s.Routes) > 0 {
		return s.Routes
	}
	return HostRoutesFrom(IngressHostBackends(s.Ingresses))
}

// IngressHostBackends 这些 Ingress 里每个域名 → 它自己的后端（namespace/service，去重、排序），按 K8s Ingress 的语义：
//   - 一条规则的后端只归它写的那个域名；同一个域名写在几条规则、几个 Ingress 里时合到一起；
//   - defaultBackend 接的是没匹配上任何规则的请求：域名没写路径、或没有兜底的路径（/ 的前缀匹配）时，也是这个域名的后端；
//   - 没写 host 的规则没有域名可归。它与写了 host 的规则同时存在时谁接由控制器定，不猜。
//
// 没有后端的域名也列出（空切片）：它仍是对外地址
func IngressHostBackends(ingresses []Ingress) map[string][]string {
	catchAll := map[string]bool{} // 有兜底路径的域名：请求到不了 defaultBackend
	for i := range ingresses {
		for _, rule := range ingresses[i].Spec.Rules {
			catchAll[rule.Host] = catchAll[rule.Host] || slices.ContainsFunc(rule.Paths, matchesEveryPath)
		}
	}
	hosts := map[string][]string{}
	add := func(host, namespace string, b *IngressBackend) {
		if b == nil || b.Service == nil || b.Service.Name == "" {
			return
		}
		if key := namespace + "/" + b.Service.Name; !slices.Contains(hosts[host], key) {
			hosts[host] = append(hosts[host], key)
		}
	}
	for i := range ingresses {
		ing := &ingresses[i]
		for _, rule := range ing.Spec.Rules {
			if rule.Host == "" {
				continue
			}
			if hosts[rule.Host] == nil {
				hosts[rule.Host] = []string{}
			}
			for _, p := range rule.Paths {
				add(rule.Host, ing.Summary.Namespace, p.Backend)
			}
			if !catchAll[rule.Host] {
				add(rule.Host, ing.Summary.Namespace, ing.Spec.DefaultBackend)
			}
		}
	}
	for _, backends := range hosts {
		sort.Strings(backends)
	}
	return hosts
}

// matchesEveryPath 兜底的路径：/（或空）的前缀匹配；Exact 的 / 只匹配首页
func matchesEveryPath(p IngressPath) bool {
	return (p.Path == "/" || p.Path == "") && p.PathType != "Exact"
}
