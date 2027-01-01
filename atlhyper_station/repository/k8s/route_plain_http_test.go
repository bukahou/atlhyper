package k8s

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"AtlHyper/model_v3/cluster"
)

const shopHost = "shop.example.com"

func routeTo(host string, parents ...any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"namespace": "shop", "name": "checkout"},
		"spec":     map[string]any{"hostnames": []any{host}, "parentRefs": parents},
	}}
}

func parent(name string, more map[string]any) map[string]any {
	out := map[string]any{"name": name, "namespace": "gateways"}
	for k, v := range more {
		out[k] = v
	}
	return out
}

// HTTPRoute：挂到的监听全是 HTTP 才算没有 TLS；有一个 HTTPS、或分不清的都不算
func TestPlainHTTPHosts_HTTPRoute(t *testing.T) {
	plain := cluster.GatewayListener{Name: "web", Port: 80, Protocol: "HTTP"}
	secure := cluster.GatewayListener{Name: "websecure", Port: 443, Protocol: "HTTPS"}
	otherHost := cluster.GatewayListener{Name: "admin", Port: 443, Protocol: "HTTPS", Hostname: "admin.example.com"}
	wildcard := cluster.GatewayListener{Name: "wild", Port: 443, Protocol: "HTTPS", Hostname: "*.example.com"}
	gateway := func(ls ...cluster.GatewayListener) []cluster.Gateway {
		return []cluster.Gateway{{Namespace: "gateways", Name: "public", Listeners: ls}}
	}
	public := parent("public", nil)
	for _, c := range []struct {
		name     string
		gateways []cluster.Gateway
		routes   []*unstructured.Unstructured
		want     bool
	}{
		{"只有 80 端口的监听", gateway(plain), []*unstructured.Unstructured{routeTo(shopHost, public)}, true},
		{"两个监听都接", gateway(plain, secure), []*unstructured.Unstructured{routeTo(shopHost, public)}, false},
		{"指定了 HTTP 那个监听", gateway(plain, secure), []*unstructured.Unstructured{routeTo(shopHost, parent("public", map[string]any{"sectionName": "web"}))}, true},
		{"指定了 443 端口", gateway(plain, secure), []*unstructured.Unstructured{routeTo(shopHost, parent("public", map[string]any{"port": int64(443)}))}, false},
		{"HTTPS 监听是别的域名的", gateway(plain, otherHost), []*unstructured.Unstructured{routeTo(shopHost, public)}, true},
		{"HTTPS 监听的泛域名盖得住", gateway(plain, wildcard), []*unstructured.Unstructured{routeTo(shopHost, public)}, false},
		{"80 只做跳转、443 另有一条路由", gateway(plain, secure), []*unstructured.Unstructured{
			routeTo(shopHost, parent("public", map[string]any{"sectionName": "web"})), routeTo(shopHost, parent("public", map[string]any{"sectionName": "websecure"}))}, false},
		{"读不到 Gateway", nil, []*unstructured.Unstructured{routeTo(shopHost, public)}, false},
		{"不认识的协议", gateway(cluster.GatewayListener{Name: "web", Port: 80, Protocol: "example.com/custom"}), []*unstructured.Unstructured{routeTo(shopHost, public)}, false},
		{"还挂在别的东西上", gateway(plain), []*unstructured.Unstructured{routeTo(shopHost, public, parent("checkout", map[string]any{"kind": "Service", "group": ""}))}, false},
		{"指定的监听不存在", gateway(plain), []*unstructured.Unstructured{routeTo(shopHost, public, parent("public", map[string]any{"sectionName": "gone"}))}, false},
		{"没写挂在哪", gateway(plain), []*unstructured.Unstructured{routeTo(shopHost)}, false},
	} {
		var entries []RouteEntry
		for _, r := range c.routes {
			entries = append(entries, httpRouteToEntry(r))
		}
		got, listed := PlainHTTPHosts(entries, c.gateways)[shopHost]
		if !listed || got != c.want {
			t.Errorf("%s：%v（列出 %v），应为 %v", c.name, got, listed, c.want)
		}
	}
}

// Ingress：没有 tls 段盖住这个域名才算没有 TLS
func TestPlainHTTPHosts_Ingress(t *testing.T) {
	ingress := func(host string, tls ...cluster.IngressTLS) cluster.Ingress {
		return cluster.Ingress{Summary: cluster.IngressSummary{Namespace: "shop"},
			Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{{Host: host}}, TLS: tls}}
	}
	for _, c := range []struct {
		name string
		ings []cluster.Ingress
		want bool
	}{
		{"没有 tls 段", []cluster.Ingress{ingress(shopHost)}, true},
		{"tls 段是别的域名", []cluster.Ingress{ingress(shopHost, cluster.IngressTLS{Hosts: []string{"admin.example.com"}})}, true},
		{"tls 段写了它（大小写不同）", []cluster.Ingress{ingress(shopHost, cluster.IngressTLS{Hosts: []string{"Shop.example.com"}})}, false},
		{"tls 段的泛域名盖得住", []cluster.Ingress{ingress(shopHost, cluster.IngressTLS{Hosts: []string{"*.example.com"}})}, false},
		{"tls 段没写域名", []cluster.Ingress{ingress(shopHost, cluster.IngressTLS{SecretName: "shop-tls"})}, false},
		{"另一个 Ingress 给它写了 tls", []cluster.Ingress{ingress(shopHost), ingress(shopHost, cluster.IngressTLS{Hosts: []string{shopHost}})}, false},
	} {
		if got := PlainHTTPHosts(IngressesToRouteEntries(c.ings), nil)[shopHost]; got != c.want {
			t.Errorf("%s：%v，应为 %v", c.name, got, c.want)
		}
	}
	// 同一个域名 Ingress 没有 TLS、HTTPRoute 挂在 HTTPS 上：算有
	entries := append(IngressesToRouteEntries([]cluster.Ingress{ingress(shopHost)}), httpRouteToEntry(routeTo(shopHost, parent("public", nil))))
	gateways := []cluster.Gateway{{Namespace: "gateways", Name: "public", Listeners: []cluster.GatewayListener{{Name: "websecure", Port: 443, Protocol: "HTTPS"}}}}
	if PlainHTTPHosts(entries, gateways)[shopHost] {
		t.Error("两类路由里有一条有 TLS 就算有")
	}
}
