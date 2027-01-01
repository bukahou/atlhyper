// route_plain_http.go 从路由资源看一个对外域名声明没声明 TLS。

package k8s

import (
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"AtlHyper/model_v3/cluster"
)

// GatewayRef HTTPRoute 挂在哪个 Gateway 的哪个监听上
type GatewayRef struct {
	Gateway string // namespace/name；挂的不是 Gateway 时为空串
	Section string // 只挂这个名字的监听；空 = 没指定
	Port    int64  // 只挂这个端口的监听；0 = 没指定
}

// httpRouteParents HTTPRoute 的 parentRefs（没写命名空间的按 HTTPRoute 自己的补）
func httpRouteParents(u *unstructured.Unstructured) []GatewayRef {
	parents, _, _ := unstructured.NestedSlice(u.Object, "spec", "parentRefs")
	out := make([]GatewayRef, 0, len(parents))
	for _, p := range parents {
		m, ok := p.(map[string]any)
		if !ok {
			continue
		}
		var ref GatewayRef
		name, _, _ := unstructured.NestedString(m, "name")
		if kind, _, _ := unstructured.NestedString(m, "kind"); name != "" && (kind == "" || kind == "Gateway") {
			ref.Gateway = refNamespace(m, u.GetNamespace()) + "/" + name
		}
		ref.Section, _, _ = unstructured.NestedString(m, "sectionName")
		ref.Port, _, _ = unstructured.NestedInt64(m, "port")
		out = append(out, ref)
	}
	return out
}

// PlainHTTPHosts 各对外域名在路由资源里是不是只有不加密的入口：true = 带这个域名的每一条路由都没有 TLS；
// 有一条有 TLS、或分不清（读不到 Gateway、监听的协议不认识等）都为 false。
//
// ⚠️ 声明里没有 TLS 不等于从外面打不开 https：TLS 可能在路由之外终止（云负载均衡、CDN、入口控制器的默认证书、用注解配的证书），
// 用它的地方要自己试过才算数
func PlainHTTPHosts(routes []RouteEntry, gateways []cluster.Gateway) map[string]bool {
	byName := make(map[string]*cluster.Gateway, len(gateways))
	for i := range gateways {
		byName[gateways[i].Namespace+"/"+gateways[i].Name] = &gateways[i]
	}
	out := map[string]bool{}
	for _, r := range routes {
		for _, host := range r.Hostnames {
			host = strings.ToLower(host)
			if host == "" {
				continue
			}
			plain := r.PlainHTTP || attachedPlainHTTP(r.Parents, byName, host)
			if seen, ok := out[host]; ok {
				plain = plain && seen
			}
			out[host] = plain
		}
	}
	return out
}

// attachedPlainHTTP 这个域名挂到的监听全是不加密的 HTTP；有一个父级认不出来、或在它上面一个监听都对不上时为 false
func attachedPlainHTTP(parents []GatewayRef, gateways map[string]*cluster.Gateway, host string) bool {
	for _, ref := range parents {
		gw := gateways[ref.Gateway]
		if gw == nil {
			return false
		}
		attached := 0
		for _, l := range gw.Listeners {
			if (ref.Section != "" && l.Name != ref.Section) || (ref.Port != 0 && int64(l.Port) != ref.Port) || !hostMatches(l.Hostname, host) {
				continue
			}
			if l.Protocol != "HTTP" {
				return false
			}
			attached++
		}
		if attached == 0 {
			return false
		}
	}
	return len(parents) > 0
}

// hostMatches 监听或 TLS 写的域名盖不盖得住 host：空 = 任意域名，*.example.com 盖住它下面的
func hostMatches(pattern, host string) bool {
	pattern = strings.ToLower(pattern)
	if suffix, ok := strings.CutPrefix(pattern, "*"); ok {
		return strings.HasSuffix(host, suffix) && len(host) > len(suffix)
	}
	return pattern == "" || pattern == host
}

// ingressPlainHTTP 没有一个 Ingress 给这个域名写了 tls 段。tls 段没写域名时，算盖住同一个 Ingress 里的全部域名
func ingressPlainHTTP(ingresses []cluster.Ingress, host string) bool {
	for i := range ingresses {
		spec := &ingresses[i].Spec
		for _, t := range spec.TLS {
			if len(t.Hosts) == 0 && slices.ContainsFunc(spec.Rules, func(r cluster.IngressRule) bool { return strings.EqualFold(r.Host, host) }) {
				return false
			}
			if slices.ContainsFunc(t.Hosts, func(p string) bool { return hostMatches(p, strings.ToLower(host)) }) {
				return false
			}
		}
	}
	return true
}
